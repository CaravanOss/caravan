# Caravan — GitOps continuous delivery pour HashiCorp Nomad

> **Caravan** veille en permanence sur vos clusters Nomad : il compare ce qui tourne réellement avec ce qui est déclaré dans Git, montre les écarts, et les corrige (automatiquement ou sur validation).

---

## 1. Le problème

| Constat | Conséquence |
|---|---|
| Argo CD et Flux sont **liés à Kubernetes** (CRD, API kube, controllers kube) | Impossible de les pointer vers Nomad |
| Les outils CI/CD classiques (GitLab CI, GitHub Actions, Jenkins) font du **push** (`nomad job run` dans un pipeline) | Pas de détection de dérive, pas de vue de l'état réel, pas de self-healing, tokens Nomad privilégiés stockés dans la CI |
| Levant est archivé, Waypoint est abandonné | Pas d'outil officiel de déploiement déclaratif |
| Terraform (provider Nomad) est souvent utilisé en contournement | Lent, state externe, mauvaise UX pour des déploiements applicatifs fréquents, pas de vision santé/rollouts |
| Projets communautaires (nomad-ops, quelques operators GitOps) | Périmètre réduit : pas de multi-cluster sérieux, pas de RBAC, pas d'UI complète, peu de gestion des spécificités Nomad |

**Objectif de Caravan :** offrir à Nomad l'équivalent complet d'Argo CD — modèle *pull*, Git comme source de vérité, réconciliation continue, UI/CLI/API, multi-cluster, RBAC, SSO — en respectant les concepts natifs de Nomad (jobs, versions, deployments, canaries, namespaces, variables, workload identity).

---

## 2. Principes de conception

1. **Git est la source de vérité.** Toute modification de l'état désiré passe par un commit.
2. **Pull, pas push.** Caravan tourne près des clusters et tire Git ; la CI n'a plus besoin de token Nomad.
3. **Nomad-natif.** S'appuyer sur ce que Nomad sait déjà faire : `plan` (diff serveur), versions de job, `revert`, deployments, canaries, `auto_revert`, event stream. Ne pas réinventer.
4. **Observabilité avant automatisation.** Caravan doit d'abord être excellent pour *montrer* (diff, santé, historique), puis pour *agir*.
5. **Sûr par défaut.** Pas de prune ni de self-heal automatique sans opt-in explicite ; check-and-set sur chaque écriture.
6. **Se déploie sur Nomad lui-même.** Un job Nomad, aucune dépendance obligatoire à Kubernetes, Consul ou Vault.
7. **Déclaratif de bout en bout.** La configuration de Caravan (applications, projets, clusters) peut elle-même être gérée en GitOps (pattern *app-of-apps*).

---

## 3. Concepts (modèle de données)

| Concept | Équivalent Argo CD | Description |
|---|---|---|
| **Cluster** | Cluster | Une cible Nomad : adresse, région(s), méthode d'auth (token ACL, workload identity, mTLS), labels (`env=prod`, `zone=eu`). |
| **Repository** | Repository | Source Git (HTTPS/SSH, credentials, GitHub App), ou registre Nomad Pack, ou registre OCI. |
| **Project** | AppProject | Frontière de sécurité multi-équipe : repos autorisés, clusters/namespaces autorisés, types de ressources autorisés, rôles, fenêtres de sync. |
| **Application** | Application | Unité de déploiement : *source* (repo + révision + chemin + rendu) → *destination* (cluster + namespace + région) + *politique de sync*. Contient 1..N ressources Nomad. |
| **ApplicationSet** | ApplicationSet | Génère des Applications à partir de *générateurs* (liste, clusters, répertoires Git, fichiers Git, pull requests, matrice/merge). |
| **Resource** | Resource | Un objet Nomad géré : job, namespace, variable, policy ACL, volume CSI, host volume dynamique, node pool, quota… |
| **Sync** | Sync operation | Une opération d'application de l'état désiré, avec résultat, logs, révision, auteur. |

### Exemple de définition d'Application (HCL)

```hcl
application "payments-api" {
  project = "backend"

  source {
    repo     = "https://github.com/acme/deploy.git"
    revision = "main"              # branche, tag, SHA ou semver range
    path     = "apps/payments-api"

    hcl {
      var_files = ["envs/prod.vars.hcl"]
      vars      = { image_tag = "1.42.0" }
    }
  }

  destination {
    cluster   = "prod-eu"
    namespace = "payments"
    region    = "eu-west"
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
      max     = "3m"
    }
    options = ["CreateNamespace=true", "PruneLast=true"]
  }

  ignore_differences {
    job        = "payments-api"
    json_paths = ["$.TaskGroups[*].Count"]  # géré par le Nomad Autoscaler
  }
}
```

Les mêmes objets sont accessibles en YAML/JSON via l'API pour ceux qui préfèrent.

---

## 4. Fonctionnalités détaillées

### 4.1 Sources et rendu (le « repo-server »)

- **Git** : HTTPS, SSH, tokens, GitHub App, GitLab/Gitea/Bitbucket ; shallow clone, cache local, sous-modules, LFS optionnel.
- **Révisions** : branche, tag, SHA, range semver sur tags (`~1.4`), révision par PR (preview).
- **Moteurs de rendu (plugins)** :
  - **HCL brut** (`*.nomad.hcl`) — parsé via HCL2 avec support complet des `variable` blocks et fichiers `-var-file`.
  - **Nomad Pack** — rendu de packs depuis un registre avec variables.
  - **Overlays** — base + surcharges par environnement (équivalent Kustomize pour HCL : patchs JSON / merge).
  - **Jsonnet / CUE** (optionnels).
  - **Plugin de rendu externe** (protocole simple stdin/stdout ou gRPC) pour cas maison.
- **Secrets au rendu** : SOPS (age/KMS/PGP), avec la garantie que les secrets déchiffrés **ne sont jamais** affichés dans l'UI ni stockés en cache.
- **Sortie normalisée** : chaque rendu produit une liste de ressources Nomad au format API JSON + un hash de manifeste (pour savoir si un re-rendu a changé quelque chose).
- **Isolation** : le rendu s'exécute dans un processus sandboxé (timeouts, limites mémoire), car il traite du contenu de repos potentiellement non fiable.

### 4.2 Réconciliation (le cœur)

Boucle par Application :

```
fetch Git ─► render ─► compare (plan) ─► statut ─► [sync si autorisé] ─► suivre le rollout ─► santé
```

- **Déclencheurs** : webhook Git (push), polling (défaut 3 min, configurable), événement Nomad (event stream `Job`, `Deployment`, `Allocation`), action manuelle.
- **Comparaison** : utiliser l'endpoint **`/v1/job/:id/plan` avec `diff=true`** plutôt qu'un diff naïf. Nomad normalise et remplit les valeurs par défaut ; le plan serveur donne un diff fiable et indique le *type* de changement (`None`, `Edited`, `Added`, `Deleted`) et les annotations (`forces create/destroy`, `in-place update`, `canary`).
- **Statut de sync** : `Synced`, `OutOfSync`, `Unknown`, avec la liste des ressources concernées.
- **Self-heal** : si quelqu'un fait `nomad job run` / `nomad job stop` à la main, Caravan détecte la dérive et la corrige (si activé), sinon il l'affiche.
- **Écritures sûres** : enregistrement avec **check-and-set** (`EnforceIndex` + `JobModifyIndex`) pour ne jamais écraser une modification concurrente sans le savoir.
- **Prune** : ressource supprimée de Git → `stop` (défaut) ou `stop + purge` (option). Jamais de prune d'une ressource non possédée par l'Application.
- **Ownership / tracking** : Caravan doit savoir quelles ressources il possède.
  - ⚠️ **Ne pas** écrire le SHA de commit dans `job.meta` : le meta de job est propagé aux tâches, donc le changer à chaque commit provoquerait des remplacements d'allocations inutiles.
  - Stocker un marqueur **stable** (`meta { "caravan.io/app" = "payments-api" }`) et garder la correspondance révision ↔ version de job dans la base de Caravan (ou dans une Nomad Variable `caravan/apps/<app>`).
- **Gestion des cas spécifiques Nomad** :
  - Changement de `type` de job (service → batch) : nécessite stop puis register → demander confirmation ou option `Replace=true`.
  - Jobs **periodic** et **parameterized** : les jobs enfants dispatchés ne sont pas de la dérive ; les ignorer.
  - Jobs **batch/sysbatch** terminés : ne pas les relancer en boucle ; « Synced » = spec identique, pas « en cours d'exécution ».
  - **Count** géré par le Nomad Autoscaler ou `nomad job scale` : ignorable via `ignore_differences`.
  - Jobs **stoppés** ou **GC** : distinguer « absent » de « stoppé ».
  - Templates Consul/Vault/Nomad dans les tâches : leur re-rendu côté client n'est pas de la dérive.
- **Ordonnancement (sync waves)** : annotation `caravan.io/sync-wave = "-1"` sur une ressource ; Caravan applique vague par vague en attendant la santé de la précédente (ex. namespace → variables → base de données → API).
- **Hooks** : jobs batch `PreSync`, `Sync`, `PostSync`, `SyncFail` (migrations DB, smoke tests, notifications). Politique de suppression du hook (`BeforeHookCreation`, `HookSucceeded`).
- **Retry avec backoff**, et verrous pour qu'une seule opération de sync tourne par Application.
- **Sync sélectif** : appliquer une seule ressource ; **dry-run** ; **sync forcé**.
- **Fenêtres de sync** : par Project, plages autorisées/interdites (ex. pas de déploiement prod le vendredi après 16h), avec override manuel tracé.

### 4.3 Santé (health)

Statuts : `Healthy`, `Progressing`, `Degraded`, `Suspended`, `Missing`, `Unknown`.

| Ressource | Calcul de santé |
|---|---|
| Job `service` | Dernier deployment (`successful` / `running` / `failed` / `paused` pour canaries), allocations running vs `count`, health checks Nomad et/ou Consul |
| Job `system` | Allocations placées sur tous les nœuds éligibles |
| Job `batch` / `sysbatch` | Allocations `complete` vs `failed` |
| `periodic` / `parameterized` | `Healthy` si enregistré ; état du dernier enfant visible à part |
| Namespace, Variable, ACL | Existe et identique |
| Volume CSI | Schedulable, contrôleur/nœuds healthy |

- **Checks personnalisés** en Lua ou CEL (comme Argo CD) pour étendre/remplacer le calcul.
- Remontée des causes : « 2/3 allocs en `pending` : contrainte non satisfaite (`node.class = gpu`) » en exploitant les `PlacementFailures` / `FailedTGAllocs` des évaluations.

### 4.4 Rollouts et rollback

- **Suivi natif** des deployments Nomad : rolling, `max_parallel`, `canary`, `auto_revert`, `auto_promote`.
- **Promotion de canaries** : bouton UI / CLI `caravan app promote`, ou automatique après **analyse** (requêtes Prometheus/Datadog, taux d'erreurs, latence) — phase 3 (« Caravan Rollouts »).
- **Rollback** deux modes :
  1. **Rapide** : `nomad job revert` vers une version précédente (Caravan passe alors en `OutOfSync` volontairement et l'auto-sync est suspendu jusqu'à décision).
  2. **GitOps** : Caravan ouvre un commit / une PR de revert dans le repo.
- **Historique** : chaque sync liée à (révision Git, auteur, version de job Nomad, deployment ID, résultat).

### 4.5 Multi-cluster, multi-région, multi-tenant

- Enregistrement de N clusters Nomad (et de leurs régions fédérées).
- Authentification de Caravan vers Nomad :
  - **Token ACL par cluster** (et idéalement par Project, pour du moindre privilège) ;
  - **Workload Identity** (JWT) quand Caravan tourne lui-même dans Nomad ;
  - **mTLS** pour les clusters avec TLS.
- Génération des politiques ACL minimales nécessaires (`caravan cluster add` affiche la policy à créer).
- Les Projects limitent quelles Applications peuvent cibler quels clusters/namespaces.

### 4.6 ApplicationSets (génération à l'échelle)

Générateurs :
- **List** — liste statique.
- **Clusters** — une app par cluster correspondant à un sélecteur de labels.
- **Git directories / files** — une app par dossier `apps/*` ou par fichier `config.json`.
- **Pull Request** — environnements de preview éphémères par PR (GitHub/GitLab), supprimés à la fermeture.
- **Matrix / Merge** — combinaisons (ex. chaque app × chaque cluster prod).

Avec stratégie de déploiement progressive entre clusters (d'abord `staging`, puis `prod-eu`, puis `prod-us`).

### 4.7 Ressources Nomad gérées (au-delà des jobs)

Par ordre de priorité :
1. Jobs (tous types)
2. Namespaces
3. Nomad Variables (valeurs non sensibles en clair ; sensibles via SOPS/Vault)
4. ACL policies, roles, binding rules, auth methods
5. Volumes CSI et host volumes dynamiques
6. Node pools
7. Quotas, Sentinel policies (Nomad Enterprise)
8. (Extension) intentions/config entries Consul, rôles Vault — via plugins

### 4.8 Secrets

- Caravan **ne stocke pas** de secrets applicatifs.
- Recommandé : Nomad Variables ou Vault référencés depuis les `template` des jobs.
- Supporté au rendu : SOPS ; injection de valeurs depuis Vault/Nomad Variables dans les variables HCL (plugin).
- Les credentials de Caravan (repos, clusters) sont chiffrés au repos (clé maître / KMS / Vault transit).
- Masquage systématique dans l'UI, les logs et les diffs.

### 4.9 Interfaces

**UI web**
- Vue liste des Applications (filtres par projet, cluster, statut sync/santé, labels).
- **Vue arbre** : Application → Jobs → Task groups → Allocations → Tasks (+ Namespaces, Variables…), avec couleurs de santé.
- **Diff** côte-à-côte (Git vs live) avec les annotations du plan Nomad (« remplacera 3 allocations », « mise à jour in-place »).
- Historique et rollback en un clic.
- **Logs** des tâches en streaming, événements d'allocation, raisons d'échec de placement.
- Exec dans une tâche (désactivé par défaut, soumis au RBAC, audité).
- Actions : sync, refresh, hard refresh (re-rendu sans cache), promote, pause/reprise d'auto-sync, restart d'allocations, scale (si non géré par Git).

**CLI `caravan`**
```
caravan login
caravan cluster add|list|rm
caravan repo add|list
caravan project create|get
caravan app create|get|list|diff|sync|history|rollback|promote|logs|delete
caravan appset create|get|list
caravan admin export|import|settings
```

**API**
- gRPC + REST (gateway) documentée OpenAPI, tokens d'API par projet/rôle.
- Provider **Terraform** pour Caravan lui-même (optionnel, phase ultérieure).

### 4.10 Sécurité et RBAC

- **SSO** : OIDC (Keycloak, Okta, Google, Azure AD, GitHub), groupes mappés vers rôles.
- **Utilisateurs locaux** pour le bootstrap uniquement.
- **RBAC** de type Casbin : `(sujet, ressource, action, objet)` — ex. `role:backend-dev, applications, sync, backend/*`.
- Rôles par Project + rôles globaux (`admin`, `readonly`).
- **Journal d'audit** immuable : qui a fait quoi, quand, sur quelle révision (exportable vers SIEM).
- Vérification de **signatures de commits** (GPG/SSH/gitsign) avant sync — optionnel par Project.

### 4.11 Notifications et intégrations

- Sorties : Slack, Microsoft Teams, Discord, email, webhooks génériques, PagerDuty/Opsgenie.
- Triggers : `on-sync-succeeded`, `on-sync-failed`, `on-health-degraded`, `on-deployed`, `on-drift-detected`.
- Templates de messages personnalisables.
- **Statuts de commit** Git (GitHub checks, GitLab commit status) : « déployé sur prod-eu ✓ ».
- Entrée : webhooks GitHub/GitLab/Gitea/Bitbucket (signature vérifiée).

### 4.12 Mise à jour d'images (« Caravan Image Updater »)

- Surveille des registres (Docker Hub, GHCR, ECR, Harbor…) selon une stratégie (semver, latest, digest, regex).
- Écrit le nouveau tag **dans Git** (commit direct ou PR) — jamais directement dans Nomad.

### 4.13 Observabilité de Caravan

- Métriques Prometheus : nombre d'apps par statut, durée de réconciliation, durée de rendu, erreurs Git/Nomad, file d'attente, syncs par résultat.
- Logs structurés JSON, niveaux configurables.
- Traces OpenTelemetry (fetch → render → plan → register).
- Dashboards Grafana fournis.
- Endpoints `/healthz` et `/readyz`.

---

## 5. Architecture

```
            ┌──────────── Git (GitHub/GitLab/Gitea) ───────────┐
            │  webhooks                                       │ clone/fetch
            ▼                                                 ▼
┌─────────────────────┐   gRPC   ┌─────────────────────┐   ┌─────────────────────┐
│  caravan-server        │◄────────►│  caravan-controller    │──►│  caravan-repo-server   │
│  API REST/gRPC, UI, │          │  boucles de         │   │  clone, cache,      │
│  SSO, RBAC, audit   │          │  réconciliation,    │   │  rendu HCL/Pack/    │
└─────────┬───────────┘          │  sync, health       │   │  SOPS (sandboxé)    │
          │                      └──────────┬──────────┘   └─────────────────────┘
          │                                 │ API Nomad (plan, register, revert,
          ▼                                 │ deployments, event stream)
   ┌─────────────┐                          ▼
   │  Stockage   │            ┌──────────┐ ┌──────────┐ ┌──────────┐
   │ SQLite/Bolt │            │ Nomad    │ │ Nomad    │ │ Nomad    │
   │ ou Postgres │            │ staging  │ │ prod-eu  │ │ prod-us  │
   └─────────────┘            └──────────┘ └──────────┘ └──────────┘
          + caravan-notifier, caravan-image-updater (optionnels)
```

- **Langage** : Go (client API Nomad officiel, librairies HCL2 de HashiCorp, écosystème Git `go-git`).
- **Composants** séparables mais livrés dans **un seul binaire** (`caravan server`, `caravan controller`, `caravan repo-server`) ; mode « tout-en-un » pour les petits déploiements.
- **Stockage** :
  - Mode simple : SQLite / BoltDB embarqué.
  - Mode HA : PostgreSQL.
  - Les définitions (Applications, Projects) peuvent aussi vivre uniquement dans Git (mode *déclaratif pur*).
- **Haute disponibilité** : plusieurs réplicas ; élection de leader du controller via **verrous de Nomad Variables** (pas besoin de Consul) ; sharding des Applications par cluster pour la montée en charge.
- **Cache** : manifestes rendus indexés par (repo, SHA, chemin, paramètres) ; état live alimenté par l'event stream Nomad pour éviter le polling agressif.
- **UI** : React/TypeScript servie par `caravan-server`, mises à jour temps réel via Server-Sent Events / WebSocket.
- **Déploiement** : job Nomad officiel (`caravan.nomad.hcl`), Nomad Pack, image Docker, binaire, package Debian/RPM.

### Cibles de performance (v1)
- 1 000 Applications / 20 clusters sur un seul controller.
- Détection de dérive < 30 s via event stream ; sync déclenchée < 10 s après un webhook.
- Rendu mis en cache : aucun re-rendu si le SHA et les paramètres n'ont pas changé.

---

## 6. Structure de repo GitOps recommandée

```
deploy/
├── caravan/                      # Caravan se gère lui-même (app-of-apps)
│   ├── projects.hcl
│   ├── clusters.hcl
│   └── applications/
│       ├── payments-api.hcl
│       └── platform.appset.hcl
├── apps/
│   └── payments-api/
│       ├── job.nomad.hcl
│       ├── variables.hcl
│       └── envs/
│           ├── staging.vars.hcl
│           └── prod.vars.hcl
└── platform/
    ├── namespaces.hcl
    ├── acl/
    └── volumes/
```

---

## 7. Feuille de route

### Phase 0 — Fondations (MVP technique)
- Un cluster, une Application définie dans un fichier de config.
- Source Git + HCL brut + var files.
- Diff via `plan`, statut Synced/OutOfSync, sync manuelle et automatique, prune basique.
- Santé des jobs `service` et `batch`.
- CLI minimale (`caravan app list|diff|sync`).
- Caravan déployé comme job Nomad.

### Phase 1 — Produit utilisable (v0.x)
- Multi-applications, Projects, multi-clusters.
- Self-heal, check-and-set, ownership, `ignore_differences`.
- Webhooks Git, event stream Nomad.
- UI : liste, arbre, diff, historique, logs.
- Rollback (`revert`), promotion de canaries.
- Auth locale + OIDC, RBAC simple, audit log.
- Notifications Slack/webhook.
- Métriques Prometheus.

### Phase 2 — v1.0 « production-ready »
- ApplicationSets (list, clusters, git, PR, matrix).
- Sync waves et hooks.
- Nomad Pack, SOPS, overlays.
- Namespaces, Variables, ACL, volumes comme ressources gérées.
- HA (Postgres + élection de leader), sharding.
- Fenêtres de sync, vérification des signatures de commits.
- Statuts de commit Git, notifications complètes.
- Documentation complète, chart de référence (job Nomad + Pack).

### Phase 3 — Au-delà
- **Caravan Rollouts** : canary/blue-green pilotés par analyse de métriques, promotion/rollback automatiques.
- **Caravan Image Updater**.
- Plugins de rendu et de santé (SDK).
- Provider Terraform pour Caravan, intégration Backstage.
- Vue « fleet » multi-régions, déploiements progressifs inter-clusters.
- Fonctionnalités entreprise éventuelles (Sentinel, quotas, SSO avancé, support).

---

## 8. Critères d'acceptation du MVP

1. Pousser un commit qui change `image` dans `job.nomad.hcl` → Caravan détecte (webhook ou polling), affiche le diff, déploie, et passe `Healthy` quand le deployment Nomad est `successful`.
2. Faire `nomad job stop` à la main → Caravan signale `OutOfSync` (et relance si self-heal).
3. Supprimer le fichier du job dans Git → avec `prune = true`, le job est stoppé ; sans, il est marqué « orphelin ».
4. Un deployment qui échoue (`auto_revert`) → Caravan passe `Degraded` et notifie.
5. Le Nomad Autoscaler change le `count` → aucune dérive signalée si `ignore_differences` est configuré.
6. Aucun token Nomad n'est nécessaire dans la CI.

---

## 9. Risques et questions ouvertes

- **Normalisation des jobs** : bien couvrir les cas où `plan` signale des différences « cosmétiques » (valeurs par défaut, ordre). Prévoir une suite de tests de non-régression sur de nombreuses versions de Nomad (matrice de compatibilité, ex. 3 dernières versions mineures).
- **Coût des `plan`** : un plan crée une évaluation côté serveur ; limiter la fréquence, s'appuyer sur le hash de rendu + l'event stream pour ne planifier que si nécessaire.
- **Jobs multi-régions** (Enterprise) : définir la sémantique de santé et de rollback.
- **Ressources partagées** entre Applications : détecter les conflits d'ownership et refuser.
- **Nom** : vérifier la disponibilité du nom « Caravan » (GitHub org, domaine, marque) avant publication.
- **Licence** : open source (Apache 2.0 / MPL 2.0) recommandé pour l'adoption, éventuel modèle open-core.
