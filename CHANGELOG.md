# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Preview of the control plane: `caravan server` on PostgreSQL with its own certificate
  authority, `caravan cluster create|list|delete|token`, and `caravan agent join` to enrol
  an agent with a single-use token that pins the server's CA.
- Enrolled agents stay connected to the control plane: they report their applications,
  take syncs and refreshes from it (`caravan cluster get|sync|refresh`), renew their
  certificate on their own, and keep reconciling while it is unreachable. Several servers
  can share one database.
- The control plane holds the applications and repository credentials of every cluster
  (`caravan cluster app|repo`); each enrolled agent receives those of its cluster within
  seconds, reports the version it runs, and keeps deploying the last one it received
  while the control plane is unreachable.
- Web interface of the control plane, served by `caravan server`: clusters and their agents,
  enrolment tokens, and the applications and repositories of every cluster, with syncs and
  refreshes. The web UI of an enrolled agent shows its applications and repositories as read-only.
- Syncs started from the control plane show the result of a dry run (in its web interface and with
  `caravan cluster sync --dry-run`) and can confirm deletions over the safety limits (`--confirm-prune`).

## [0.1.0] - 2026-12-15

### Added

- Caravan agent: watches Git repositories and keeps Nomad jobs in sync with them.
- HCL configuration file with applications, repository credentials and sync policies.
- Rendering of HCL2 job files through the Nomad parse API, with variable files and inline variables; JSON jobs.
- Diff based on Nomad's plan, with readable changes and their impact on allocations.
- Manual and automatic syncs, dry run, prune with safety limits, self-heal, retries with backoff.
- Sync waves and `PreSync`, `PostSync` and `SyncFail` hooks.
- Health assessment for service, batch, system and periodic jobs, deployments and canaries.
- Ownership of jobs recorded in Nomad Variables; conflicts between applications are refused.
- Web UI, `caravan` CLI and HTTP API; Git webhooks for GitHub, GitLab, Gitea and Forgejo.
- Web UI built with BoardUI: applications grouped by state in a list or a board, changes shown as a diff,
  sync steps, command menu (⌘K), keyboard shortcuts, and settings with light, dark and midnight themes,
  accent colours and a compact density.
- The health of a deployment in progress shows the last error of its failing allocations.
- Configuration in the web UI: without a configuration file, the Nomad connection, repositories
  (HTTPS token or SSH key), applications, notifications and agent settings are edited in *Settings*,
  tested before saving and applied without restart. Secrets are encrypted at rest (AES-256-GCM)
  and never returned by the API.
- A setup checklist on first start; the API token is generated, printed once and rotatable from the UI
  or with `caravan token reset`.
- Notifications to Slack, Discord and signed webhooks for syncs, health changes and drift.
- Commit statuses on GitHub, GitLab, Gitea and Forgejo.
- Rollback to any earlier commit from the history or with `caravan app rollback`; the application stays
  on that commit until the latest one is synced again.
- A TLS server name for the Nomad connection (`tls_server_name`), to verify Nomad's certificate when the
  address is not listed in it; clearer errors for TLS mistakes in the connection test.
- An ACL policy for Caravan's Nomad token, `deploy/nomad/caravan.policy.hcl`, checked by the end-to-end test.
- A page for each job: allocations with ports, tasks, CPU and memory use and events; live logs
  with a filter and download; the Git file, the rendered job and the job in Nomad with a full diff;
  and an optional console in the running tasks (off by default, `console = true`), opened with a
  single-use ticket and limited to the application's jobs.
- Prometheus metrics on `/metrics`, optionally protected by a token.
- Container image (`ghcr.io/caravanoss/caravan`) and Docker Compose file; `CARAVAN_*` environment variables.
- The agent listens on port 9090 by default (was 8080).
- CI with an end-to-end test against Nomad 1.9 and 2.1, and a release workflow publishing
  binaries and multi-arch images.

[Unreleased]: https://github.com/CaravanOss/caravan/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/CaravanOss/caravan/releases/tag/v0.1.0
