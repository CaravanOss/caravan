# Ward

**GitOps continuous delivery for [HashiCorp Nomad](https://www.nomadproject.io/).**

Ward keeps your Nomad jobs exactly as they are described in Git. It watches your
repositories, shows what differs from what is running, and applies the changes —
when you click *Sync*, or automatically. Think of it as Argo CD, built for Nomad.

[![CI](https://github.com/Ward-Oss/ward/actions/workflows/ci.yml/badge.svg)](https://github.com/Ward-Oss/ward/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

![Applications](docs/images/applications.png)

> **Status: early development.** Ward is usable for testing but its configuration
> format and API may still change before 1.0. See the [v1 specification](docs/design/spec-v1.md)
> for where the project is going.

## Why Ward?

Argo CD and Flux only work with Kubernetes. With Nomad, teams usually run
`nomad job run` from a CI pipeline: nothing notices when someone changes a job by
hand, there is no single place to see what is deployed, and the CI needs a
privileged Nomad token.

Ward brings the GitOps model to Nomad:

- **Git is the source of truth.** Every change goes through a commit.
- **See before you apply.** Ward uses Nomad's own `plan` to show exactly what will
  change and what Nomad will do to your allocations.
- **Drift detection and self-heal.** Changes made directly in Nomad are detected
  within seconds and, if you want, reverted.
- **Safe by default.** Auto-sync, pruning and self-heal are opt-in. Ward never
  deletes every job of an application without confirmation, never takes over a job
  it did not create without being asked, and uses check-and-set writes so it never
  silently overwrites a concurrent change.
- **Nomad-native.** Hooks, sync waves, canary promotion, deployments and health
  are built on Nomad concepts. Ward never modifies your jobs to track them.

## Features

| | |
|---|---|
| Sources | Git (HTTPS, SSH, tokens), branches, tags or commits; HCL2 jobs with variable files and inline variables; JSON jobs |
| Sync | Manual or automatic, dry run, prune, self-heal, retries with backoff, `ignore_differences` (for example for the Nomad Autoscaler) |
| Ordering | Sync waves and `PreSync` / `PostSync` / `SyncFail` hook jobs (for database migrations, smoke tests…) |
| Health | Per job type (service, batch, system, periodic), deployments, canaries, readable failure reasons |
| Interfaces | Web UI, `ward` CLI, HTTP API, Git webhooks (GitHub, GitLab, Gitea/Forgejo) |

![Changes](docs/images/changes.png)

## The interface

- **Every list says what to do next.** Applications are grouped by state (needs attention,
  out of sync, deploying, healthy) with one plain sentence each, in a list or a board.
- **Changes read like a code review**: each setting with its value in Nomad and in Git,
  and what Nomad will do to the allocations.
- **Keyboard first.** <kbd>⌘</kbd> <kbd>K</kbd> (<kbd>Ctrl</kbd> <kbd>K</kbd>) opens a command menu to jump to
  an application, sync, refresh or change the theme; <kbd>S</kbd> syncs, <kbd>R</kbd> refreshes,
  <kbd>?</kbd> lists every shortcut.
- **Themes**: light, dark and midnight (or follow the system), seven accent colours, and a
  compact density, in *Settings*. Preferences stay in your browser.

![Settings](docs/images/settings.png)

## Quick start

You need [Go](https://go.dev/dl/) 1.26+, [Node.js](https://nodejs.org/) 22+, `git` and a Nomad cluster
(a local `nomad agent -dev` works).

```sh
git clone https://github.com/Ward-Oss/ward.git
cd ward
make build            # builds the web UI and bin/ward
```

Create a configuration file, `ward.hcl`:

```hcl
cluster "local" {
  address = "http://127.0.0.1:4646"
  # token = env("NOMAD_TOKEN")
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

Start the agent and open <http://127.0.0.1:8080>:

```sh
./bin/ward agent --config ward.hcl
```

Or use the CLI:

```sh
ward app list
ward app diff hello
ward app sync hello --wait
```

A complete, commented example lives in [`examples/ward.hcl`](examples/ward.hcl).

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

  # Changes Ward must not report or revert, here counts managed by the autoscaler.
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
  username = "ward"
  password = env("GITHUB_TOKEN")
}

repository "infra" {
  url          = "git@gitlab.example.com:ops/infra.git"
  ssh_key_file = "/etc/ward/ssh/id_ed25519"
}
```

### Agent

```hcl
agent {
  listen          = "127.0.0.1:8080"
  data_dir        = "/var/lib/ward"
  poll_interval   = "3m"
  api_token       = env("WARD_API_TOKEN")      # required by the UI, CLI and API when set
  webhook_secret  = env("WARD_WEBHOOK_SECRET") # verifies Git webhooks
  state_namespace = "default"                  # where Ward stores its Nomad Variables
}
```

### Annotations in job files

Comments at the top of a job file control how Ward handles it:

```hcl
# ward:sync-wave = -1                    # deploy before wave 0 (default), after wave -2
# ward:hook = PreSync                    # PreSync, PostSync or SyncFail (batch jobs only)
# ward:hook-delete-policy = HookSucceeded
# ward:prune = false                     # never delete this job automatically
job "migrate" {
  type = "batch"
  # ...
}
```

### Webhooks

Point your Git provider's push webhook to `https://<ward>/api/v1/webhooks/git`
with the `webhook_secret` as secret. Ward refreshes immediately instead of waiting
for the next poll.

## How it works

1. Ward fetches the repository and renders each job file with the **Nomad cluster's own
   parser** (`/v1/jobs/parse`), so the result is exactly what `nomad job run` would submit.
2. It asks Nomad to **plan** each job: the plan's diff decides whether the job is in sync.
3. A sync registers changed jobs wave by wave, with a check-and-set on the job version
   that was planned, runs hooks, and stops jobs removed from Git if pruning is enabled.
4. Which jobs belong to which application is recorded in Nomad Variables
   (`ward/apps/<application>`), never inside the jobs.

Ward needs a Nomad token allowed to read and write jobs in the managed namespaces,
read and write variables under `ward/` in the state namespace, and, with
`create_namespace`, manage namespaces. It is tested with Nomad 2.1 and requires
Nomad Variables (Nomad 1.4 or later).

## Development

```sh
make test     # Go tests (with the race detector)
make lint     # gofmt, go vet and the TypeScript type check
make dev      # run the UI with hot reload against an agent on :8080
```

See [CONTRIBUTING.md](CONTRIBUTING.md) to get started, and
[docs/design](docs/design) for the design documents.

## License

Ward is licensed under the [Apache License 2.0](LICENSE). The web interface is built with
[BoardUI](https://github.com/BoardUI/boardui) components (MIT); see
[web/THIRD_PARTY_NOTICES.md](web/THIRD_PARTY_NOTICES.md).

Ward is an independent project, not affiliated with or endorsed by HashiCorp or IBM.
Nomad is a trademark of HashiCorp.
