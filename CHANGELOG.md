# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Ward agent: watches Git repositories and keeps Nomad jobs in sync with them.
- HCL configuration file with applications, repository credentials and sync policies.
- Rendering of HCL2 job files through the Nomad parse API, with variable files and inline variables; JSON jobs.
- Diff based on Nomad's plan, with readable changes and their impact on allocations.
- Manual and automatic syncs, dry run, prune with safety limits, self-heal, retries with backoff.
- Sync waves and `PreSync`, `PostSync` and `SyncFail` hooks.
- Health assessment for service, batch, system and periodic jobs, deployments and canaries.
- Ownership of jobs recorded in Nomad Variables; conflicts between applications are refused.
- Web UI, `ward` CLI and HTTP API; Git webhooks for GitHub, GitLab, Gitea and Forgejo.
- Web UI built with BoardUI: applications grouped by state in a list or a board, changes shown as a diff,
  sync steps, command menu (⌘K), keyboard shortcuts, and settings with light, dark and midnight themes,
  accent colours and a compact density.
- The health of a deployment in progress shows the last error of its failing allocations.
