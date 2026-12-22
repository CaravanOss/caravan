<p align="center">
  <img src="docs/images/logo.png" alt="Caravan" width="280">
</p>

# Caravan

**GitOps continuous delivery for [HashiCorp Nomad](https://www.nomadproject.io/).**

Caravan keeps your Nomad jobs exactly as they are described in Git. It watches your
repositories, shows what differs from what is running, and applies the changes —
when you click *Sync*, or automatically.

[![CI](https://github.com/CaravanOss/caravan/actions/workflows/ci.yml/badge.svg)](https://github.com/CaravanOss/caravan/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

![Applications](docs/images/applications.png)

> **Status: early development.** Caravan is usable for testing but its configuration
> format and API may still change before 1.0. See the [v1 specification](docs/design/spec-v1.md)
> for where the project is going.

## Why Caravan?

With Nomad, teams usually run
`nomad job run` from a CI pipeline: nothing notices when someone changes a job by
hand, there is no single place to see what is deployed, and the CI needs a
privileged Nomad token.

Caravan brings the GitOps model to Nomad:

- **Git is the source of truth.** Every change goes through a commit.
- **See before you apply.** Caravan uses Nomad's own `plan` to show exactly what will
  change and what Nomad will do to your allocations.
- **Drift detection and self-heal.** Changes made directly in Nomad are detected
  within seconds and, if you want, reverted.
- **Safe by default.** Auto-sync, pruning and self-heal are opt-in. Caravan never
  deletes every job of an application without confirmation, never takes over a job
  it did not create without being asked, and uses check-and-set writes so it never
  silently overwrites a concurrent change.
- **Nomad-native.** Hooks, sync waves, canary promotion, deployments and health
  are built on Nomad concepts. Caravan never modifies your jobs to track them.

## Features

| | |
|---|---|
| Sources | Git (HTTPS, SSH, tokens), branches, tags or commits; HCL2 jobs with variable files and inline variables; JSON jobs |
| Sync | Manual or automatic, dry run, prune, self-heal, retries with backoff, `ignore_differences` (for example for the Nomad Autoscaler) |
| Ordering | Sync waves and `PreSync` / `PostSync` / `SyncFail` hook jobs (for database migrations, smoke tests…) |
| Health | Per job type (service, batch, system, periodic), deployments, canaries, readable failure reasons |
| Interfaces | Web UI, `caravan` CLI, HTTP API, Git webhooks (GitHub, GitLab, Gitea/Forgejo) |
| Setup | One container; Nomad, repositories, applications and notifications configured in the web UI, or a configuration file |
| Feedback | Slack, Discord and webhook notifications, commit statuses, Prometheus metrics |
| Recovery | Roll back to any earlier commit from the history |

![Changes](docs/images/changes.png)

## The interface

- **Every list says what to do next.** Applications are grouped by state (needs attention,
  out of sync, deploying, healthy) with one plain sentence each, in a list or a board.
- **Changes read like a code review**: each setting with its value in Nomad and in Git,
  and what Nomad will do to the allocations.
- **Every job has its own page**: its allocations with their ports, tasks, CPU and memory
  use and Nomad's events; its **logs**, live, with a filter; its **definition**, from the Git
  file to the job in Nomad, with a full diff between them; and an optional **console** in
  the running tasks.
- **Keyboard first.** <kbd>⌘</kbd> <kbd>K</kbd> (<kbd>Ctrl</kbd> <kbd>K</kbd>) opens a command menu to jump to
  an application, sync, refresh or change the theme; <kbd>S</kbd> syncs, <kbd>R</kbd> refreshes,
  <kbd>?</kbd> lists every shortcut.
- **Themes**: light, dark and midnight (or follow the system), seven accent colours, and a
  compact density, in *Settings*. Preferences stay in your browser.

![Settings](docs/images/settings.png)

## Quick start

Run Caravan in a container and configure everything in the browser:

```sh
docker run -d --name caravan -p 9090:9090 -v caravan-data:/data ghcr.io/caravanoss/caravan:latest
docker logs caravan        # shows the API token, once
```

Open <http://localhost:9090>, paste the token, then follow the three setup steps:

1. **Connect to Nomad**: the address of your cluster and an ACL token. *Test connection*
   checks that the token can read jobs and Caravan's Nomad Variables before saving.
2. **Add a private repository** (optional): an HTTPS token or an SSH key.
3. **Create an application**: a repository, a branch, the folder holding your
   `*.nomad.hcl` files, a namespace and a sync policy.

Caravan keeps this configuration in its data volume. Secrets (Nomad token, Git
credentials, webhook URLs) are encrypted there and never sent back to the browser.

With Docker Compose, [`docker-compose.yml`](docker-compose.yml) does the same:

```sh
docker compose up -d
docker compose logs caravan
```

When Nomad runs on the same machine, use `http://host.docker.internal:4646` as its address
(the Compose file maps that name to the host).

### With a configuration file

To keep Caravan's configuration in Git instead (GitOps for the GitOps tool), write a
`caravan.hcl` and pass it with `--config`. The interface then shows the configuration
read-only.

```hcl
cluster "local" {
  address = "http://127.0.0.1:4646"
  # token           = env("NOMAD_TOKEN")
  # ca_cert         = "/etc/caravan/nomad-ca.pem"   # with TLS
  # tls_server_name = "server.global.nomad"      # when the address is not in the certificate
}

application "hello" {
  source {
    repo     = "https://github.com/your-org/deploy.git"
    revision = "main"
    path     = "apps/hello"   # directory containing *.nomad.hcl files
  }
  destination {
    namespace = "default"
  }
}
```

```sh
caravan agent --config caravan.hcl
```

A complete, commented example lives in [`examples/caravan.hcl`](examples/caravan.hcl).
To build from source you need Go 1.26+, Node.js 22+ and `git`: `make build` produces `bin/caravan`.

### The CLI

```sh
export CARAVAN_ADDR=http://127.0.0.1:9090 CARAVAN_TOKEN=<token>
caravan app list
caravan app diff hello
caravan app sync hello --wait
caravan app history hello
caravan app rollback hello 3f2a9c1      # deploy an earlier commit again
```

### Environment variables

| Variable | Default | |
|---|---|---|
| `CARAVAN_LISTEN` | `127.0.0.1:9090` (`0.0.0.0:9090` in the image) | Address of the UI and API |
| `CARAVAN_DATA_DIR` | `.caravan` (`/data` in the image) | Git cache and, without a file, the configuration |
| `CARAVAN_CONFIG` | | Configuration file; `./caravan.hcl` is used when present |
| `CARAVAN_API_TOKEN` | generated | Fixes the API token instead of generating one |
| `CARAVAN_SECRET_KEY` | generated in the data directory | Passphrase hashed with SHA-256 to encrypt stored secrets (use a long random string) |
| `CARAVAN_LOG_LEVEL`, `CARAVAN_LOG_FORMAT` | `info`, `text` | `debug`…`error`; `text` or `json` |

Lost the token? `caravan token reset --data-dir <dir>` prints a new one, or create one
in *Settings › Agent & security*.

## Configuration

### Applications

```hcl
application "payments-api" {
  project = "backend"

  source {
    repo      = "git@github.com:acme/deploy.git"
    revision  = "main"                    # branch, tag, commit SHA or HEAD
    path      = "apps/payments-api"
    include   = ["*.nomad.hcl"]           # default: *.nomad.hcl, *.nomad, *.nomad.json
    var_files = ["envs/prod.vars.hcl"]    # relative to path
    vars      = { image_tag = "1.42.0" }  # override the variable files
  }

  destination {
    namespace = "payments"
  }

  sync_policy {
    automated {            # remove this block for manual syncs only
      prune     = true     # stop jobs removed from Git
      self_heal = true     # revert changes made directly in Nomad
    }
    create_namespace = true
    adopt_existing   = false   # take over jobs that already exist in Nomad
    max_prune        = 3       # never prune more jobs at once without confirmation
    health_timeout   = "10m"
    retry {
      limit   = 5
      backoff = "10s"
      factor  = 2
      max     = "5m"
    }
  }

  # Changes Caravan must not report or revert, here counts managed by the autoscaler.
  ignore_differences {
    paths = ["TaskGroups[*].Count"]
  }
}
```

### Repositories

Credentials are attached to a repository URL:

```hcl
repository "deploy" {
  url      = "https://github.com/acme/deploy.git"
  username = "caravan"
  password = env("GITHUB_TOKEN")
}

repository "infra" {
  url          = "git@gitlab.example.com:ops/infra.git"
  ssh_key_file = "/etc/caravan/ssh/id_ed25519"
}
```

Everything below can also be set in the web interface, under *Settings*.

### Agent

```hcl
agent {
  listen          = "127.0.0.1:9090"
  data_dir        = "/var/lib/caravan"
  poll_interval   = "3m"
  api_token       = env("CARAVAN_API_TOKEN")      # required by the UI, CLI and API when set
  webhook_secret  = env("CARAVAN_WEBHOOK_SECRET") # verifies Git webhooks
  state_namespace = "default"                  # where Caravan stores its Nomad Variables
  external_url    = "https://caravan.example.com" # links in notifications and commit statuses
  metrics_token   = env("CARAVAN_METRICS_TOKEN")  # optional bearer token for /metrics
  console         = false                      # a shell in the running tasks, from the job pages
}
```

The console works like `nomad alloc exec`: anyone with the API token can then run commands
in the applications' containers, so it is off by default. Nomad's token also needs the
`alloc-exec` capability. Caravan logs every session.

### Notifications

```hcl
notification "team" {
  type         = "slack"                  # slack, discord or webhook
  url          = env("SLACK_WEBHOOK_URL")
  events       = ["sync.failed", "health.degraded", "health.recovered"]
  applications = ["payments"]             # all applications when omitted
}
```

Events: `sync.started`, `sync.succeeded`, `sync.failed`, `health.degraded`,
`health.recovered` and `drift.detected` (a job changed in Nomad by hand). By default
Caravan sends the sync results and health changes. A `webhook` notification receives
each event as JSON; with a `secret`, Caravan signs the body with HMAC-SHA256 in the
`X-Caravan-Signature: sha256=<hex>` header.

### Commit statuses

Caravan can mark each commit as deploying, deployed or failed in GitHub, GitLab, Gitea or
Forgejo, under the context `caravan/<application>`:

```hcl
repository "deploy" {
  url      = "https://github.com/acme/deploy.git"
  password = env("GITHUB_TOKEN")

  commit_status {
    token = env("GITHUB_STATUS_TOKEN")   # GitHub: "Commit statuses: write"
    # provider   = "gitea"               # detected for github.com, gitlab.com and codeberg.org
    # api_url    = "https://git.example.com/api/v1"
    # repository = "acme/deploy"         # read from the URL by default
  }
}
```

### Rollback

*History* lists every sync. *Roll back to this commit* deploys an earlier commit again,
or from the CLI: `caravan app rollback <app> <commit>`. The application then stays on that
commit: auto-sync does not deploy newer commits and self-heal keeps the old one in
place, until someone syncs the latest commit again (*Deploy the latest commit*).

### Metrics

`/metrics` serves Prometheus metrics: `caravan_sync_total`, `caravan_sync_duration_seconds`,
`caravan_refresh_duration_seconds`, `caravan_refresh_errors_total`, `caravan_notifications_total`,
`caravan_app_info` (sync and health status of each application),
`caravan_app_out_of_sync_resources`, `caravan_nomad_up` and `caravan_build_info`.

```yaml
scrape_configs:
  - job_name: caravan
    static_configs: [{ targets: ["caravan:9090"] }]
    # authorization: { credentials: <metrics_token> }
```

### Annotations in job files

Comments at the top of a job file control how Caravan handles it:

```hcl
# caravan:sync-wave = -1                    # deploy before wave 0 (default), after wave -2
# caravan:hook = PreSync                    # PreSync, PostSync or SyncFail (batch jobs only)
# caravan:hook-delete-policy = HookSucceeded
# caravan:prune = false                     # never delete this job automatically
job "migrate" {
  type = "batch"
  # ...
}
```

### Webhooks

Point your Git provider's push webhook to `https://<caravan>/api/v1/webhooks/git`
with the `webhook_secret` as secret (*Settings › Agent & security* shows the URL).
When `webhook_secret` is not set and API authentication is enabled, the endpoint
requires the API bearer token instead. Caravan refreshes immediately instead of waiting
for the next poll.

## How it works

1. Caravan fetches the repository and renders each job file with the **Nomad cluster's own
   parser** (`/v1/jobs/parse`), so the result is exactly what `nomad job run` would submit.
2. It asks Nomad to **plan** each job: the plan's diff decides whether the job is in sync.
3. A sync registers changed jobs wave by wave, with a check-and-set on the job version
   that was planned, runs hooks, and stops jobs removed from Git if pruning is enabled.
4. Which jobs belong to which application is recorded in Nomad Variables
   (`caravan/apps/<application>`), never inside the jobs.

Caravan needs a Nomad token allowed to read and write jobs in the managed namespaces,
read and write variables under `caravan/` in the state namespace, and, with
`create_namespace`, manage namespaces. [`deploy/nomad/caravan.policy.hcl`](deploy/nomad/caravan.policy.hcl)
is a ready-made ACL policy:

```sh
nomad acl policy apply -description "Caravan GitOps agent" caravan deploy/nomad/caravan.policy.hcl
nomad acl token create -name caravan -policy caravan    # give Caravan the Secret ID
```

With TLS, give Caravan the CA certificate that signed Nomad's certificate. If the address
is not listed in that certificate (a container reaching the host, an IP that changed),
set the server name to check instead: certificates made by `nomad tls cert create`
are valid for `server.<region>.nomad`, so usually `server.global.nomad`. It is tested with Nomad 1.9 and 2.1 and requires
Nomad Variables (Nomad 1.4 or later).

## Control plane (preview)

One agent manages one Nomad cluster. To manage several clusters from one place, Caravan
is getting a control plane, `caravan server`, backed by PostgreSQL. Agents connect *out*
to it, so nothing in a cluster has to accept incoming connections. The control plane holds
the applications and the repository credentials of every cluster; each agent receives
those of its own cluster and reports their state back. It is driven from its
web interface or from the command line.

```sh
export CARAVAN_DATABASE_URL=postgres://caravan:secret@db:5432/caravan
export CARAVAN_SECRET_KEY=$(openssl rand -hex 32)    # keep it: it encrypts the stored secrets
caravan server --gateway-url https://caravan.example.com:9443
```

The server serves its web interface and its API on `127.0.0.1:9080` (`--listen`) and the **agent gateway** on
`:9443` (`--gateway-listen`), over TLS with its own certificate authority. On the first
start it prints an administrator API token, once (`caravan server token reset` makes a new
one). Open http://127.0.0.1:9080 and sign in with it to create a cluster, enrol its agent and
add applications, or do the same from the command line:

```sh
export CARAVAN_SERVER=http://127.0.0.1:9080 CARAVAN_TOKEN=cvna_...
caravan cluster create prod-eu --label env=prod
caravan cluster token prod-eu          # a single-use token, valid for an hour
```

Where the agent of that cluster runs:

```sh
caravan agent join --token cvnj_...
```

The token holds the gateway's address and the fingerprint of the certificate authority:
the agent checks that it reaches the right server before sending anything. The agent
creates its private key, which never leaves its machine, and receives a client certificate
valid for 30 days, stored in `<data dir>/controlplane`. It renews it on its own ten days
before it expires.

From then on, `caravan agent` takes its applications and repositories from the control
plane, and only from it: an enrolled agent whose configuration declares its own refuses to
start. Its configuration keeps the Nomad address, the listen address and the other local
settings. It reconnects when the connection drops, and keeps reconciling meanwhile with the
last configuration it received, which it also deploys at start when the control plane is
unreachable.

```sh
echo "$GITHUB_TOKEN" | caravan cluster repo add deploy \
  --url https://github.com/acme/deploy.git --username x-access-token --password-stdin
caravan cluster app create web --cluster prod-eu \
  --repo https://github.com/acme/deploy.git --path apps/web --revision main \
  --namespace web --create-namespace --auto-sync --prune
caravan cluster get prod-eu                    # its agents, their configuration, the applications
caravan cluster sync prod-eu web --prune       # sync an application through its agent
caravan cluster sync prod-eu web --prune --dry-run    # only show what it would do
caravan cluster app delete web                 # its jobs keep running, no longer managed
```

An agent receives the credentials of the repositories its applications use, and no others.
Secrets are encrypted in the database with `CARAVAN_SECRET_KEY` and never returned by the API.

Several servers can share the database: commands reach the agent through whichever server
it is connected to (PostgreSQL `LISTEN/NOTIFY`). Deleting a cluster revokes its agents.

## Development

```sh
make test     # Go tests (with the race detector)
make e2e      # end-to-end test against a Nomad agent (see CONTRIBUTING.md)
make lint     # gofmt, go vet and the TypeScript type check
make dev      # run the UI with hot reload against an agent on :9090
make dev-db   # a disposable PostgreSQL for the control plane tests
make generate # regenerate the API code (proto/) and the database queries (sqlc)
```

See [CONTRIBUTING.md](CONTRIBUTING.md) to get started, and
[docs/design](docs/design) for the design documents.

## License

Caravan is licensed under the [Apache License 2.0](LICENSE). The web interface is built with
[BoardUI](https://github.com/BoardUI/boardui) components (MIT); see
[web/THIRD_PARTY_NOTICES.md](web/THIRD_PARTY_NOTICES.md).

Caravan is an independent project, not affiliated with or endorsed by HashiCorp or IBM.
Nomad is a trademark of HashiCorp.
