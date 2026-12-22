# Caravan v1 — Spécification

> Plateforme GitOps native pour HashiCorp Nomad. Self-hosted en v1, conçue dès le départ pour pouvoir devenir un service cloud (Caravan Cloud) sans réécriture.

Document de référence pour la v1. Il fusionne `SPEC.md` (vision Caravan, spécificités Nomad) et `specification.md` (vision produit NomadCD), et tranche les choix techniques.

---

## 0. Synthèse de la comparaison

| Sujet | `specification.md` | `SPEC.md` | Retenu pour la v1 |
|---|---|---|---|
| Architecture | Control plane + **agents** par cluster (option B) | Control plane qui appelle directement les clusters | **Control plane + agents** : obligatoire pour un futur cloud (connexion sortante uniquement, clusters privés) |
| Modèle multi-tenant | Organization → Project → Application | Project → Application | **Organization dès le départ** (une seule org en self-hosted, N en cloud) |
| Format des définitions | YAML façon Kubernetes | HCL | **HCL** (langue native des utilisateurs Nomad) ; JSON via l'API |
| Diff | « comparer les configurations » | Endpoint `plan` de Nomad | **`plan` Nomad** (diff serveur fiable, annotations de changement) |
| Parsing HCL | « utiliser les outils officiels » | HCL2 embarqué | **Endpoint `/v1/jobs/parse` du cluster cible** (aucune dépendance au code BUSL de Nomad, version de parseur identique au cluster) |
| Stockage | PostgreSQL + Redis + NATS | SQLite ou Postgres | **PostgreSQL uniquement** (file de tâches incluse) : une seule dépendance à opérer |
| Statuts | 9 statuts mélangés | Sync et santé séparés | **Deux axes séparés** : Sync (`Synced/OutOfSync/Unknown`) × Santé (`Healthy/Progressing/Degraded/Suspended/Missing/Unknown`) + état d'opération (`Running/Succeeded/Failed`) |
| Ownership | — | Marqueur dans `job.meta` | **Aucune modification du job** : propriété enregistrée dans une Nomad Variable (le job déployé = exactement celui de Git) |
| Policy engine | Règles YAML, phase 4 | — | **Garde-fous CEL en v1** (registres autorisés, limites de ressources obligatoires…) |
| Cas spécifiques Nomad | — | periodic, parameterized, batch, autoscaler, CAS | **Tous repris** |
| Rollback | GitOps + opérationnel | `revert` + PR de revert | Les deux ; PR de revert en v1.1 |
| Environment promotion | Oui | ApplicationSets | **v1.1** (avec ApplicationSets) |
| Écrans UI | Overview, Apps, Détails (10 onglets), Clusters, Activity, Settings | Arbre, diff annoté | **Union des deux** |
| CLI | dont `app wait --healthy` | `caravan …` | **Union des deux** |

---

## 1. Périmètre de la v1

### Inclus

1. Organisation, projets, utilisateurs, rôles, tokens d'API, SSO OIDC.
2. Clusters Nomad enregistrés via un **agent** (le binaire tout-en-un embarque un agent local).
3. Dépôts Git : HTTPS/SSH, tokens, webhooks (GitHub, GitLab, Gitea/Forgejo, Bitbucket), polling.
4. Applications : sources HCL/JSON + fichiers de variables par environnement, destination, politique de sync.
5. Ressources gérées : **jobs (tous types)** et **namespaces**.
6. Réconciliation : diff via `plan`, sync manuel/auto, self-heal, prune sécurisé, check-and-set, retry/backoff, `ignore_differences`.
7. Ordonnancement : **sync waves** et **hooks** (`PreSync`, `PostSync`, `SyncFail`).
8. Santé par type de job, causes d'échec lisibles.
9. Déploiements : suivi des deployments Nomad, promotion manuelle des canaries, rollback (révision Git précédente ou `job revert`).
10. Garde-fous : restrictions de projet, fenêtres de sync, règles CEL.
11. UI web complète, CLI `caravan`, API publique.
12. Notifications (Slack, Teams, Discord, email, webhook) et statuts de commit Git.
13. Journal d'audit, métriques Prometheus, traces OpenTelemetry.
14. Export/import de la configuration.

### Reporté

| Version | Fonctionnalité |
|---|---|
| v1.1 | ApplicationSets (générateurs list, clusters, Git, PR, matrix), promotion entre environnements, SOPS, Nomad Variables et ACL comme ressources gérées, PR de revert, GitHub App |
| v1.2 | Nomad Pack, volumes CSI et host volumes, node pools, Image Updater |
| v2 | Progressive delivery par analyse de métriques, dépendances entre applications, catalogue, coûts, multi-région Enterprise |
| Cloud | Caravan Cloud multi-tenant (voir §12) |

---

## 2. Architecture

```
                        Utilisateurs (UI · CLI · API · CI)
                                       │ HTTPS
                                       ▼
┌──────────────────────────── CARAVAN CONTROL PLANE ─────────────────────────────┐
│  caravan server  (stateless, N réplicas)                                       │
│   • API publique (Connect: gRPC + JSON/HTTP)   • UI web embarquée           │
│   • Authn OIDC / tokens, RBAC, audit           • Réception des webhooks Git │
│   • Agent gateway (flux gRPC bidirectionnels)  • Notifications              │
│   • Workers de tâches asynchrones (River sur Postgres)                      │
└───────────────┬──────────────────────────────────────────▲──────────────────┘
                │ PostgreSQL                               │ connexion SORTANTE
                ▼                                          │ de l'agent (mTLS)
          ┌───────────┐                                    │
          │ Postgres  │            ┌───────────────────────┴───────────────┐
          └───────────┘            │ caravan agent (1 actif par cluster)      │
                                   │  • fetch Git + rendu (parse Nomad)    │
                                   │  • plan / register / stop / revert    │
                                   │  • event stream Nomad → santé         │
                                   │  • continue de réconcilier si le      │
                                   │    control plane est injoignable      │
                                   └───────────────────┬───────────────────┘
                                                       │ API Nomad (local)
                                                       ▼
                                                 Cluster Nomad
```

### 2.1 Répartition des responsabilités

| Control plane | Agent |
|---|---|
| Source de vérité de la **configuration Caravan** (orgs, projets, apps, rôles) | Exécute la **réconciliation** des applications de son cluster |
| Authentification, RBAC, audit | Clone Git, rend les jobs, appelle `plan`, applique |
| Agrégation des statuts, historique, UI | Calcule la santé à partir de l'event stream |
| Webhooks Git → envoie un signal `refresh` à l'agent | Remonte statuts, diffs, événements, résultats de sync |
| Notifications, statuts de commit | Proxy des logs d'allocation à la demande |

**Pourquoi l'agent fait le fetch Git et le rendu :** les credentials Git et le contenu des dépôts restent dans le réseau du client, ce qui est indispensable pour le futur cloud. Le parsing se fait via le cluster cible, donc avec exactement sa version de Nomad.

### 2.2 Protocole agent ↔ control plane

- L'agent ouvre **un flux gRPC bidirectionnel sortant** (HTTP/2, mTLS). Aucun port entrant côté cluster.
- **Enrôlement** : `caravan agent join --token <jeton à usage unique>`. Le control plane émet un certificat client (CA interne de Caravan, durée 30 jours, renouvellement automatique).
- Messages descendants : `AppSpecSnapshot` (versionné), `Refresh`, `Sync`, `Promote`, `Rollback`, `Terminate`, `StreamLogs`.
- Messages montants : `AppStatus`, `ResourceTree`, `Diff`, `OperationUpdate`, `Event`, `LogChunk`, `Heartbeat`.
- L'agent garde un **cache local** (bbolt) du dernier snapshot de config : si le control plane est indisponible, il continue l'auto-sync et le self-heal, puis remonte l'historique au retour.
- Les opérations ont un identifiant unique et sont **idempotentes** (reprise après coupure ou redémarrage).

### 2.3 Haute disponibilité

- `caravan server` : sans état, N réplicas derrière un load balancer. Diffusion inter-réplicas via `LISTEN/NOTIFY` de Postgres.
- `caravan agent` : 2+ réplicas par cluster ; **un seul actif**, élu via un **verrou de Nomad Variable** (Nomad ≥ 1.7). Bascule en moins de 30 s.
- Mode **tout-en-un** (`caravan server --embedded-agent`) pour les petites installations : un processus, un cluster local.

---

## 3. Stack technique

| Couche | Choix | Raison |
|---|---|---|
| Langage backend | **Go 1.24+** | Écosystème HashiCorp, binaire statique, concurrence |
| Client Nomad | **`github.com/hashicorp/nomad/api`** (module séparé, licence MPL-2.0) | Officiel. ⚠️ Ne **jamais** importer le module principal `hashicorp/nomad` (BUSL-1.1, problématique pour un service cloud concurrent) |
| Parsing HCL des jobs | Endpoint **`/v1/jobs/parse`** (avec `Variables` et `Canonicalize`) | Pas de code BUSL, parseur identique au cluster |
| Parsing des fichiers Caravan | `hashicorp/hcl/v2` + `gohcl` (MPL-2.0) | Définitions Application/Project en HCL |
| Git | **CLI `git`** pilotée par Go (livrée dans l'image) | Plus robuste que go-git sur gros dépôts, SSH, LFS et protocoles récents |
| API | **Connect-RPC** (`connectrpc.com`) + Protobuf, outillage **buf** | Une seule définition → gRPC, gRPC-Web et JSON/HTTP ; clients Go et TypeScript générés |
| Base de données | **PostgreSQL 15+**, driver **pgx v5** | Seule dépendance d'infrastructure |
| Requêtes SQL | **sqlc** | SQL explicite et typé, sans ORM |
| Migrations | **goose** (embarquées dans le binaire) | Appliquées au démarrage |
| File de tâches | **River** (file sur Postgres) | Remplace Redis et NATS : sync, notifications, nettoyage, retries |
| Cache local de l'agent | **bbolt** | Embarqué, un fichier |
| Policies / health custom | **CEL** (`google/cel-go`) | Sandboxé, rapide, connu (Kubernetes) ; un seul langage pour policies et santé |
| Auth | `coreos/go-oidc` + `golang.org/x/oauth2` ; sessions en cookie chiffré ; tokens d'API hachés (argon2id) | Standard |
| Chiffrement des credentials | **Chiffrement d'enveloppe** AES-256-GCM : clé par organisation, chiffrée par une clé maître (fichier/variable d'environnement en v1 ; Vault Transit et KMS en v1.1) | Prêt pour une clé par tenant en cloud |
| Logs | `log/slog` (JSON) | Standard |
| Métriques et traces | `prometheus/client_golang`, **OpenTelemetry** | Standard |
| CLI | **cobra** | Standard |
| UI | **React 19 + TypeScript + Vite**, **TanStack Router/Query**, **Tailwind + shadcn/ui**, **Monaco** (diff), **React Flow** (arbre de ressources) | Embarquée dans le binaire via `embed.FS` |
| Temps réel UI | Flux serveur Connect (server-streaming) | Pas de WebSocket à gérer à part |
| Tests | `testing` + **testcontainers-go** (Postgres) + **vrais agents Nomad en mode `-dev`** dans la CI ; Playwright pour l'UI | Matrice de versions Nomad |
| Packaging | **GoReleaser** : binaires linux/darwin amd64/arm64, image OCI (distroless + git), .deb/.rpm, job Nomad officiel | |
| Licence | **Apache-2.0** pour le cœur | Adoption ; le cloud et d'éventuelles fonctions entreprise restent séparés |

**Compatibilité Nomad :** v1 supporte Nomad **≥ 1.7**. La CI teste les 3 dernières versions mineures + la LTS.

---

## 4. Modèle de ressources Caravan

Toutes les ressources ont : `id` (UUID), `org_id`, `name` (DNS-1123, unique dans son scope), `labels`, `created_at`, `updated_at`, `resource_version` (pour le check-and-set API).

Elles sont déclarables **en HCL dans Git** (app-of-apps : Caravan se gère lui-même) ou via API/CLI/UI.

### 4.1 Cluster

```hcl
cluster "prod-eu" {
  labels = { env = "prod", region = "eu" }
  # rempli par l'agent à l'enrôlement :
  # nomad_version, regions, namespaces, node_pools, agent_status
}
```

### 4.2 Repository

```hcl
repository "deploy" {
  url        = "git@github.com:acme/deploy.git"
  credential = "github-deploy-key"   # référence à un credential chiffré
  webhook_secret_ref = "github-webhook"
}
```

### 4.3 Project

```hcl
project "backend" {
  description = "Équipe backend"

  source_repos = ["git@github.com:acme/deploy.git"]

  destination {
    cluster   = "prod-*"
    namespace = "payments-*"
  }

  sync_window "no-friday-evening" {
    kind     = "deny"
    schedule = "0 16 * * 5"     # cron
    duration = "64h"
    manual_sync_allowed = true   # override possible et audité
  }

  policies = ["allowed-registries", "require-resources"]

  role "deployers" {
    groups  = ["oidc:backend-team"]
    actions = ["app:get", "app:sync", "app:rollback", "app:promote"]
  }
}
```

### 4.4 Application

```hcl
application "payments-api" {
  project = "backend"

  source {
    repo     = "git@github.com:acme/deploy.git"
    revision = "main"                       # branche | tag | SHA
    path     = "apps/payments-api"
    include  = ["*.nomad.hcl", "*.nomad.json"]
    var_files = ["envs/prod.vars.hcl"]
    vars      = { image_tag = "1.42.0" }
  }

  destination {
    cluster   = "prod-eu"
    namespace = "payments"
  }

  sync_policy {
    automated {
      prune     = true
      self_heal = true
    }
    retry {
      limit   = 5
      backoff = "10s"
      factor  = 2
      max     = "5m"
    }
    create_namespace = true
    prune_last       = true
    prune_protection {
      max_resources = 1        # au-delà, prune bloqué → validation manuelle
    }
  }

  ignore_differences {
    job   = "payments-api"
    paths = ["TaskGroups[*].Count"]   # géré par le Nomad Autoscaler
  }

  notify = ["slack-backend"]
}
```

### 4.5 Policy (CEL)

```hcl
policy "allowed-registries" {
  description = "Images uniquement depuis le registre interne"
  severity    = "deny"          # deny | warn
  match { resource = "job" }
  rule = <<CEL
    job.TaskGroups.all(g, g.Tasks.all(t,
      t.Driver != "docker" || t.Config.image.startsWith("registry.acme.com/")))
  CEL
}

policy "require-resources" {
  severity = "deny"
  match { resource = "job" }
  rule = "job.TaskGroups.all(g, g.Tasks.all(t, t.Resources.MemoryMB > 0))"
}
```

Les policies sont évaluées **avant chaque sync** sur le job rendu. Une violation `deny` bloque le sync, une violation `warn` est affichée et notifiée.

### 4.6 Annotations dans les fichiers de jobs

Les annotations Caravan passent par un **commentaire d'en-tête** : rien n'est injecté dans le job Nomad.

```hcl
# caravan:sync-wave = -1
# caravan:hook = PreSync
# caravan:hook-delete-policy = HookSucceeded
# caravan:prune = false
job "payments-migrate" {
  type = "batch"
  ...
}
```

---

## 5. Moteur de réconciliation (agent)

### 5.1 Boucle

```
déclencheur ─► fetch Git (cache par SHA) ─► rendu (/v1/jobs/parse) ─► policies CEL
    ─► plan par ressource (diff=true) ─► normalisation (ignore_differences)
    ─► statut Sync ─► [opération de sync si auto ou demandée]
    ─► suivi des deployments / allocations ─► statut Santé ─► remontée au control plane
```

**Déclencheurs :** webhook (relayé par le control plane), polling (3 min par défaut, avec jitter), event stream Nomad (`Job`, `Deployment`, `Allocation`, `Evaluation`), action utilisateur, retour en ligne du control plane.

**Rendu :**
1. Sélectionner les fichiers du `path` selon `include`.
2. Concaténer les `var_files` et les `vars` en une chaîne de variables HCL.
3. Pour chaque fichier, appeler `ParseHCLOpts{JobHCL, Variables, Canonicalize: true}` (les fichiers JSON sont décodés directement).
4. Appliquer `destination.namespace` (refus si le fichier déclare un autre namespace) et la région.
5. Calculer un **hash de rendu** = hash(SHA Git, path, vars, versions). Si le hash est inchangé et que l'état live n'a émis aucun événement, ne pas relancer `plan` (économise des évaluations serveur).

**Diff :**
- `Jobs().Plan(job, diff=true)` pour chaque job. Résultat `Diff.Type == "None"` → synchronisé.
- Application de `ignore_differences` sur l'arbre de diff retourné.
- Les annotations Nomad (`forces create`, `forces destroy`, `forces in-place update`, `canary`) sont conservées pour l'UI.
- Le plan crée une évaluation : il est limité par cluster (rate limit configurable, 10/s par défaut).

### 5.2 Opération de sync

1. Prendre le **verrou de l'application** (une seule opération à la fois).
2. Vérifier les fenêtres de sync et les policies.
3. Ordonner par **wave** (croissant), hooks `PreSync` en premier.
4. Pour chaque wave :
   - `Register` avec **`EnforceIndex=true` + `JobModifyIndex`** issu du plan. En cas de conflit, refaire le plan puis retenter.
   - Attendre la santé de la wave (deployment `successful`, batch `complete`) avant la suivante, avec un timeout configurable.
5. **Prune** (en dernier si `prune_last`) : `Deregister` sans purge par défaut. Les garde-fous s'appliquent (voir 5.4).
6. Hooks `PostSync` en cas de succès, `SyncFail` en cas d'échec.
7. Enregistrer le résultat : révision Git, versions de job Nomad obtenues, IDs de deployment, durée, auteur.

**Retry :** backoff exponentiel. Après `limit` échecs sur la **même révision**, l'auto-sync de cette révision s'arrête (pas de boucle infinie) jusqu'à un nouveau commit ou une action manuelle.

### 5.3 Ownership (propriété des ressources)

- Aucune donnée Caravan n'est injectée dans les jobs, donc le job déployé est identique à Git.
- L'agent tient un **registre de propriété** dans une Nomad Variable `caravan/ownership/<app-id>` (namespace `caravan`) : liste des `(namespace, job_id)` possédés, plus la version de job attendue.
- Il est copié dans Postgres pour l'UI.
- **Conflit** : si une ressource est déjà possédée par une autre application, le sync est refusé avec une erreur explicite.
- **Adoption** : un job existant non possédé est signalé comme « non géré » ; il est adopté au premier sync si l'utilisateur le confirme (ou si l'option `adopt_existing = true` est active).

### 5.4 Prune sécurisé

- Ne prune **que** des ressources du registre de propriété.
- `caravan:prune = false` sur un fichier : la ressource n'est jamais prunée.
- `prune_protection.max_resources` : au-delà, le prune est bloqué. Ce garde-fou protège notamment d'un `path` vidé par erreur.
- Si le rendu renvoie **zéro ressource**, le prune est toujours refusé sans confirmation explicite.
- Les jobs prunés sont arrêtés, pas purgés. La purge est une option (`prune_purge = true`).

### 5.5 Cas spécifiques Nomad

| Cas | Comportement |
|---|---|
| Changement de `type` de job | Le plan le signale : sync refusé sauf option `replace = true` (stop puis register) |
| Jobs `periodic` / `parameterized` | Les enfants (`<job>/periodic-…`, `<job>/dispatch-…`) sont ignorés pour le sync. Santé = dernier enfant, affiché à part |
| `batch` / `sysbatch` terminés | Synced si la spec est identique ; jamais relancés automatiquement |
| `count` modifié par l'autoscaler ou `nomad job scale` | Ignorable via `ignore_differences` ; un preset `autoscaler = true` l'active automatiquement si un bloc `scaling` existe |
| Job stoppé à la main (`Stop=true`) | OutOfSync. Avec self-heal : re-register |
| Job purgé / GC | `Missing` |
| Re-rendu des `template` (Consul/Vault/Variables) côté client | Pas de dérive (hors spec) |
| `nomad job revert` hors Caravan | OutOfSync, affiché comme « rollback manuel détecté » |
| Job multi-région (Enterprise) | Non supporté en v1 : erreur explicite |

---

## 6. Santé

Deux axes indépendants, plus l'état de la dernière opération :

- **Sync** : `Synced` · `OutOfSync` · `Unknown`
- **Santé** : `Healthy` · `Progressing` · `Degraded` · `Suspended` · `Missing` · `Unknown`
- **Opération** : `Running` · `Succeeded` · `Failed` · `Terminated`

| Ressource | Règle |
|---|---|
| `service` | `Progressing` si un deployment est `running` ; `Suspended` si un deployment est `paused` ou si des canaries attendent une promotion ; `Degraded` si deployment `failed` ou allocations running < count pendant plus d'un seuil ; sinon `Healthy` (allocs saines = count, checks OK) |
| `system` | Allocations running sur tous les nœuds éligibles |
| `batch` / `sysbatch` | `Progressing` si allocations en cours, `Healthy` si `complete`, `Degraded` si `failed` après épuisement des reschedules |
| `periodic` / `parameterized` | `Healthy` si enregistré et non stoppé ; état du dernier enfant en information |
| `namespace` | Existe |
| Application | Le pire statut parmi ses ressources |

- **Health checks custom** en CEL par type de ressource (même moteur que les policies).
- **Causes lisibles** : l'agent lit les `FailedTGAllocs` des évaluations, les `TaskStates`/`Events` et le `RestartCount`. Exemples : « 2/3 allocations non placées : contrainte `${node.class} = gpu` non satisfaite (0/12 nœuds) », « tâche `api` redémarrée 5 fois : exit code 137 (OOM) ».
- **Indicateurs collectés** : allocations désirées, running, pending, failed, lost, healthy ; statut du deployment ; version du job ; restarts ; CPU et mémoire (stats d'allocation, à la demande).

---

## 7. Déploiements et rollback

- **Suivi des deployments Nomad** : rolling, `max_parallel`, canaries, `auto_revert`, `auto_promote`, `progress_deadline`.
- **Promotion manuelle des canaries** : UI, CLI (`caravan app promote`) ou API. Permission dédiée `app:promote`.
- **Approbation** : un projet peut exiger qu'un sync en production soit approuvé par un second utilisateur (`require_approval = true`, approbateurs = rôle). Ce sync crée une opération `PendingApproval`.
- **Rollback**, deux modes :
  1. **Vers une révision Git précédente** (mode recommandé) : l'auto-sync est suspendu, Caravan resynchronise la révision choisie dans l'historique, et l'UI indique « épinglé sur `abc123` ».
  2. **Opérationnel** : `Jobs().Revert(version)` côté Nomad. Le plus rapide, mais l'application passe OutOfSync et l'auto-sync est suspendu.
  
  Dans les deux cas, une bannière rappelle que Git n'est plus aligné. La PR de revert automatique arrive en v1.1.
- **Timeout de déploiement** : au-delà de `progress_deadline` ou du timeout Caravan, statut `Degraded` et notification.
- **Historique** : chaque opération liée à (révision, auteur, versions de job Nomad, IDs de deployment, diff appliqué, durée, résultat).

---

## 8. Sécurité, multi-tenant, RBAC

### 8.1 Hiérarchie

`Organization` → `Project` → `Application`. Les `Cluster`, `Repository`, `Credential` et `Policy` appartiennent à l'organisation ; les projets les référencent.

### 8.2 Rôles prédéfinis

| Rôle | Portée | Droits |
|---|---|---|
| `org-admin` | Organisation | Tout |
| `project-admin` | Projet | Gestion du projet et de ses applications |
| `deployer` | Projet | get, sync, rollback, promote, logs |
| `developer` | Projet | get, diff, logs, créer et modifier des applications (sans sync en production si `require_approval`) |
| `viewer` | Org / projet | Lecture |
| `auditor` | Organisation | Lecture + journal d'audit |

Les **rôles personnalisés** sont des listes d'actions (`app:sync`, `app:exec`, `cluster:create`…). Les groupes OIDC sont mappés vers des rôles.

### 8.3 Authentification

- **OIDC** (Keycloak, Okta, Entra ID, Google, GitHub via Dex, etc.).
- **Admin local** de bootstrap (désactivable).
- **Tokens d'API** liés à un projet et à un rôle, avec expiration ; stockés hachés.
- Le CLI se connecte via le **device flow** OIDC.

### 8.4 Deux niveaux de contrôle

Le RBAC de Caravan ne remplace pas les ACL Nomad. L'agent utilise un **token Nomad au moindre privilège**. `caravan cluster add` génère la policy ACL minimale (namespaces gérés + variables `caravan/*`). L'agent peut aussi utiliser la **workload identity** s'il tourne dans le cluster.

### 8.5 Protection des données

- Credentials chiffrés par chiffrement d'enveloppe (§3). Jamais renvoyés en clair par l'API.
- Masquage des valeurs sensibles (variables `*password*`, `*token*`, `*secret*`, motifs configurables) dans les diffs, logs et événements.
- `exec` dans les allocations : **désactivé par défaut**, permission `app:exec`, session auditée.
- Webhooks entrants : signature HMAC vérifiée.
- TLS partout ; mTLS entre agent et control plane.

### 8.6 Audit

Toute action qui modifie un état est journalisée (append-only, export JSON, plus tard vers un SIEM) :

```json
{
  "id": "…", "org": "acme", "actor": {"type": "user", "id": "…", "name": "john"},
  "action": "application.sync", "target": "backend/payments-api",
  "cluster": "prod-eu", "revision": "abc123", "result": "succeeded",
  "ip": "…", "user_agent": "caravan-cli/1.0.0", "timestamp": "2026-12-02T10:00:00Z"
}
```

---

## 9. Interfaces

### 9.1 UI web

| Écran | Contenu |
|---|---|
| **Overview** | Compteurs (clusters, applications, Healthy/Degraded/OutOfSync/Failed), applications en problème, activité récente |
| **Applications** | Liste filtrable (projet, cluster, statut, labels), vue carte ou tableau |
| **Application — Summary** | Source, révision déployée et cible, destination, statuts, dernière opération, boutons Sync/Refresh/Rollback/Promote |
| **— Resources** | Arbre Application → Jobs → Task groups → Allocations → Tasks (React Flow), couleurs de santé |
| **— Diff** | Diff Monaco Git ↔ live, avec les annotations du plan (« remplacera 3 allocations ») |
| **— Deployments** | Deployments Nomad, canaries, promotion |
| **— Allocations** | Tableau, statut, nœud, restarts, événements de tâche |
| **— Logs** | stdout/stderr en streaming par allocation et tâche |
| **— Events** | Événements Nomad et Caravan |
| **— History** | Opérations de sync, rollback vers une révision |
| **— Settings** | Définition (HCL/JSON), politique de sync, notifications |
| **Clusters** | État de l'agent, version Nomad, serveurs, nœuds, allocations, namespaces, node pools |
| **Activity** | Flux global des opérations et événements |
| **Settings** | Repositories, credentials, utilisateurs, projets, rôles, policies, notifications, tokens |

### 9.2 CLI `caravan`

```
caravan login <url>                      # device flow OIDC
caravan context list|use
caravan cluster add|list|get|rm          # add → jeton d'enrôlement + policy ACL Nomad
caravan repo add|list|rm
caravan project create|get|list|edit
caravan app create|get|list|edit|delete
caravan app diff|sync|refresh|history|rollback|promote|logs|status
caravan app wait <app> --healthy --synced --timeout 10m   # pour la CI
caravan policy test <policy> -f job.nomad.hcl             # tester une policy localement
caravan admin export|import
caravan server | caravan agent              # composants serveur (même binaire)
```

### 9.3 API

- Protobuf **versionné** (`caravan.v1`), exposé en gRPC, gRPC-Web et JSON/HTTP via Connect.
- Ressources : `Organizations`, `Projects`, `Clusters`, `Repositories`, `Credentials`, `Applications` (+ `Sync`, `Diff`, `Rollback`, `Promote`, `Watch` en streaming), `Operations`, `Events`, `Policies`, `AuditLogs`, `Tokens`.
- Check-and-set via `resource_version`. Pagination par curseur.
- **OpenAPI** générée pour la vue JSON.

### 9.4 Intégration CI

La CI n'a jamais besoin d'un token Nomad, seulement d'un token Caravan limité au projet :

```yaml
deploy:
  script:
    - caravan app sync payments-api --revision $CI_COMMIT_SHA
    - caravan app wait payments-api --healthy --timeout 10m
```

---

## 10. Notifications

- **Canaux** : Slack, Microsoft Teams, Discord, email (SMTP), webhook générique (payload JSON signé).
- **Événements** : `sync.started`, `sync.succeeded`, `sync.failed`, `health.degraded`, `health.recovered`, `drift.detected`, `deployment.canary_pending`, `rollback.triggered`, `cluster.disconnected`, `approval.requested`.
- **Abonnements** par application, projet ou cluster. Templates Go `text/template` personnalisables.
- **Statuts de commit** GitHub, GitLab et Gitea : « Caravan: payments-api déployé sur prod-eu ✓ ».
- Envoi via la file River : retries, déduplication, pas de perte si un réplica redémarre.

---

## 11. Observabilité de Caravan

- **Métriques** (`/metrics`) : `caravan_app_info{sync,health}`, `caravan_reconcile_duration_seconds`, `caravan_render_duration_seconds`, `caravan_nomad_api_requests_total{endpoint,code}`, `caravan_git_fetch_duration_seconds`, `caravan_sync_total{result}`, `caravan_agent_connected`, `caravan_queue_depth`.
- **Traces OpenTelemetry** : webhook → refresh → fetch → render → plan → register → santé.
- **Logs** slog JSON, corrélés aux traces.
- `/healthz`, `/readyz` ; dashboards Grafana et règles d'alerte fournis.

---

## 12. Préparation au cloud (Caravan Cloud plus tard)

Décisions prises dès la v1 pour que le cloud ne demande pas de réécriture :

1. **`org_id` sur toutes les tables**, et toutes les requêtes passent par un scope d'organisation (Row-Level Security Postgres activable).
2. **Agents en connexion sortante uniquement** : un client cloud n'ouvre rien vers l'extérieur.
3. **Git et rendu côté agent** : le code et les credentials Git des clients restent chez eux.
4. **Clé de chiffrement par organisation**.
5. **Control plane sans état** + Postgres + file River : passage à l'échelle horizontal.
6. **Quotas et limites par organisation** prévus dans le modèle (désactivés en self-hosted).
7. **Aucun import de code BUSL de Nomad.**
8. **Même binaire** pour self-hosted et cloud ; les fonctions cloud (facturation, inscription) vivent dans un module séparé.

---

## 13. Modèle de données (PostgreSQL)

```
organizations
users · org_memberships · groups_mappings (OIDC → rôles)
roles · role_bindings
api_tokens · sessions
projects · project_destinations · project_source_repos · sync_windows
clusters · agents (certificats, heartbeat, version)
repositories · credentials (chiffrés)
policies · project_policies
applications (spec JSONB, resource_version)
application_status (sync, health, revision, résumé, mis à jour par l'agent)
application_resources (arbre de ressources, ownership)
operations (sync/rollback/promote ; état, révision, auteur, résultat, détail JSONB)
operation_steps (waves, hooks, ressource par ressource)
approvals
events (partitionnée par mois)
notification_channels · notification_subscriptions
audit_logs (append-only, partitionnée par mois)
river_* (file de tâches)
```

Principes :
- Postgres stocke la **configuration** et l'**historique**, jamais l'état réel de Nomad comme source : l'état live vient de l'agent.
- Les specs sont en JSONB avec des colonnes indexées pour les filtres.
- Rétention configurable des événements et opérations (90 jours par défaut ; audit 1 an).

---

## 14. Organisation du code

```
caravan/
├── cmd/caravan/                 # binaire unique (server, agent, CLI)
├── proto/caravan/v1/            # définitions Protobuf (buf)
├── gen/                      # code généré (Go + TS)
├── internal/
│   ├── server/               # API Connect, authn/authz, webhooks, UI embed
│   ├── agentgw/              # passerelle agents (flux bidi, enrôlement, CA)
│   ├── agent/
│   │   ├── reconciler/       # boucle, file par application
│   │   ├── render/           # git + parse Nomad + vars
│   │   ├── diff/             # plan + ignore_differences
│   │   ├── sync/             # waves, hooks, CAS, prune
│   │   ├── health/           # règles + CEL
│   │   └── nomad/            # adaptateur API Nomad (interface mockable)
│   ├── policy/               # moteur CEL
│   ├── store/                # sqlc, migrations goose
│   ├── jobs/                 # workers River
│   ├── notify/
│   ├── crypto/               # chiffrement d'enveloppe
│   └── config/               # parsing HCL des ressources Caravan
├── web/                      # React + Vite
├── deploy/                   # job Nomad, docker-compose, exemples
└── test/e2e/                 # Nomad -dev + Postgres testcontainers
```

---

## 15. Exigences non fonctionnelles (v1)

| Exigence | Cible |
|---|---|
| Échelle | 2 000 applications, 50 clusters, 1 control plane à 3 réplicas |
| Latence webhook → début de sync | < 10 s (p95) |
| Détection de dérive (event stream) | < 30 s |
| Bascule de l'agent actif | < 30 s |
| Disponibilité de la réconciliation | Continue pendant une indisponibilité du control plane |
| Empreinte de l'agent | < 150 Mo RAM pour 200 applications |
| Démarrage rapide | `docker compose up` ou un job Nomad + Postgres → première app synchronisée en < 10 min |
| Mise à jour | Migrations automatiques ; agents compatibles N-1 avec le control plane |

---

## 16. Critères d'acceptation v1

1. Commit modifiant `image` → diff visible, sync automatique, `Healthy` quand le deployment est `successful`, statut de commit posté sur GitHub.
2. `nomad job stop` manuel → `OutOfSync` en moins de 30 s ; re-register si self-heal.
3. Suppression d'un fichier de job → stop si `prune = true`, sinon « orphelin » ; un `path` vide ne prune jamais sans confirmation.
4. Deployment en échec avec `auto_revert` → `Degraded`, notification Slack, cause lisible.
5. Autoscaler modifie `count` → aucune dérive avec le preset `autoscaler`.
6. Canary en attente → `Suspended` ; promotion par un `deployer`, refusée à un `viewer`.
7. Job batch `PreSync` de migration échoué → le sync s'arrête, hook `SyncFail` exécuté.
8. Image hors registre autorisé → sync bloqué par la policy, message clair.
9. Control plane arrêté → l'agent continue l'auto-sync ; l'historique est remonté au retour.
10. Sync de production avec `require_approval` → bloqué tant qu'un second utilisateur n'a pas approuvé.
11. CI qui fait `caravan app sync` + `caravan app wait --healthy` sans aucun token Nomad.
12. Toutes les actions ci-dessus présentes dans le journal d'audit.

---

## 17. Jalons de réalisation

| Jalon | Contenu | Résultat démontrable |
|---|---|---|
| **M1 — Noyau agent** | Adaptateur Nomad, rendu via parse, plan, sync, ownership, CLI locale (`caravan agent --config app.hcl`) | Une app synchronisée depuis Git sans control plane |
| **M2 — Control plane** | Postgres, API Connect, flux agent, enrôlement, applications et clusters | Agent distant piloté par le serveur |
| **M3 — Réconciliation complète** | Auto-sync, self-heal, prune sécurisé, waves, hooks, cas Nomad, santé | Critères 1 à 5 et 7 |
| **M4 — UI** | Overview, applications (tous les onglets), clusters, activity | Démo complète dans le navigateur |
| **M5 — Sécurité** | OIDC, RBAC, tokens, audit, chiffrement, approbations | Critères 6, 10, 12 |
| **M6 — Gouvernance et intégrations** | Policies CEL, fenêtres de sync, notifications, statuts de commit, webhooks | Critères 8 et 11 |
| **M7 — Production** | HA (agents et serveur), métriques et traces, export/import, packaging, docs, tests de charge | Critère 9, cibles du §15 → **v1.0** |

---

## 18. Questions ouvertes

1. **Nom** : vérifier la disponibilité de « Caravan » (org GitHub, domaine, marque).
2. **Licence de Nomad Pack** à vérifier avant son intégration en v1.2.
3. **Langage des définitions** : HCL seul, ou aussi YAML pour les équipes venant d'Argo CD ? Proposition : HCL seul en v1, à réévaluer selon les retours.
4. **Modèle économique** : open source complet + cloud, ou open-core (SSO avancé, audit SIEM, approbations réservés à une édition entreprise) ? À décider avant la v1.0, car cela touche l'organisation du code.

---

## 19. État d'avancement

### M1 — Noyau agent (implémenté)

L'agent fonctionne de façon autonome, sans control plane : `caravan agent --config caravan.hcl`.

Implémenté : configuration HCL, Git via la CLI `git` (miroirs nus, lecture des fichiers sans checkout), rendu via `/v1/jobs/parse`, diff via `plan`, sync manuel et automatique, dry run, self-heal, prune avec garde-fous (`max_prune`, dossier Git vide), check-and-set, ownership dans des Nomad Variables, sync waves, hooks `PreSync` / `PostSync` / `SyncFail`, `ignore_differences` (avec `PreserveCounts` pour les counts), santé par type de job, promotion des canaries, webhooks Git, UI web, CLI, historique des opérations.

Écarts par rapport à ce document, à reprendre aux jalons suivants :

| Sujet | M1 | Cible |
|---|---|---|
| API | JSON/HTTP simple servie par l'agent (`/api/v1/...`) | Connect-RPC + Protobuf au M2, avec le control plane |
| Détection de dérive | Vérification légère toutes les 10 s (`JobModifyIndex`), refresh complet périodique | Event stream Nomad (M3) |
| Stockage | Historique en fichiers JSON dans `data_dir` | PostgreSQL (M2) |
| Option `prune_last` | Supprimée : le prune a toujours lieu après l'application des waves | — |
| UI | Pas de bibliothèque de routage (un routeur minimal suffit pour 3 pages) | React Router/TanStack Router si le nombre de pages le justifie |
| Authentification | Token d'API unique (`api_token`) | OIDC, RBAC (M5) |

### M2 — Control plane (en cours)

Découpé en trois étapes, une pull request chacune :

1. **Fait** : `caravan server` sur PostgreSQL (migrations goose embarquées, requêtes sqlc, pgx), organisation `default`, CA interne par organisation (clé privée chiffrée par `CARAVAN_SECRET_KEY`), API Connect `ClusterService` (clusters, jetons d'enrôlement) protégée par un token administrateur, passerelle d'agents en TLS 1.3 avec `AgentService.Enroll`, `caravan agent join`. Le jeton d'enrôlement contient l'adresse de la passerelle et l'empreinte de la CA : l'agent vérifie la CA avant d'envoyer le secret (comme `kubeadm join --discovery-token-ca-cert-hash`, en un seul jeton).
2. **Fait** : flux bidirectionnel `AgentService.Connect` (hello → welcome, heartbeat toutes les 15 s, `last_seen_at` et `disconnected_at`, statuts des applications envoyés quand ils changent, commandes `Refresh`/`Sync` et leurs résultats), `RenewCertificate` dix jours avant l'expiration, reconnexion avec backoff (30 s max). Les commandes passent par `LISTEN/NOTIFY` : plusieurs réplicas du serveur partagent la base, l'appel API et le flux de l'agent peuvent être sur des réplicas différents. Supprimer un cluster révoque ses agents (vérifiés en base à chaque appel).
3. **Fait** : applications et dépôts dans la base (`RepositoryService`, `ApplicationService`, secrets chiffrés avec `CARAVAN_SECRET_KEY`), instantanés de configuration versionnés par cluster envoyés aux agents par le flux (changement signalé par `LISTEN/NOTIFY` au commit), version appliquée ou erreur rapportée par l'agent, dernier instantané gardé par l'agent pour démarrer sans le control plane. Un agent enrôlé ne prend ses applications que du control plane. Interface web servie par `caravan server` (clusters et enrôlement, applications, dépôts), avec le token administrateur ; `GET /api/v1/status` indique à l'interface si elle parle à un agent ou à un control plane. L'interface d'un agent enrôlé montre ses applications et ses dépôts en lecture seule. L'agent rapporte la dernière opération de chaque application avec ses étapes, ce qui donne au control plane le résultat des simulations (`dry_run`) ; `create_only` refuse de remplacer une application ou un dépôt du même nom.

Écarts : River, bbolt et la HA des agents (verrou Nomad Variable) restent à faire ; une commande est remise à l'agent connecté le plus récemment du cluster ; les tokens administrateur (SHA-256 de 256 bits aléatoires) précèdent les utilisateurs et rôles du M5.
