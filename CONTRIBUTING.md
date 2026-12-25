# Contributing to Caravan

Thank you for your interest in Caravan! Bug reports, ideas, documentation and code
are all welcome.

By participating, you agree to follow our [Code of Conduct](CODE_OF_CONDUCT.md).

## Ways to contribute

- **Report a bug** or **suggest a feature** with a [GitHub issue](https://github.com/CaravanOss/caravan/issues/new/choose).
  Please search existing issues first.
- **Report a security problem** privately, as described in [SECURITY.md](SECURITY.md). Never in a public issue.
- **Improve the documentation**: small fixes can go straight to a pull request.
- **Write code**: for anything larger than a small fix, open an issue first so we can
  agree on the approach before you spend time on it.

## Development setup

Requirements: Go 1.26+, Node.js 22+, `git`, and [Nomad](https://developer.hashicorp.com/nomad/install)
for end-to-end testing.

```sh
git clone https://github.com/CaravanOss/caravan.git
cd caravan
make build   # web UI + bin/caravan
make test    # Go tests with the race detector
make lint    # formatting, go vet and TypeScript checks
```

To try your changes against a real cluster:

```sh
nomad agent -dev                               # in another terminal
./bin/caravan agent --config examples/caravan.hcl
```

### Control plane tests

The tests of `internal/controlplane` need a PostgreSQL server; without one they are skipped.
Each test creates and drops its own database:

```sh
make dev-db                                  # PostgreSQL 17 in Docker on 127.0.0.1:55432
export CARAVAN_TEST_DATABASE_URL='postgres://caravan:caravan@127.0.0.1:55432/caravan?sslmode=disable'
make test
```

After changing `proto/` or the SQL in `internal/controlplane/db`, run `make generate` and commit
the generated code. It runs `buf` and `sqlc` with `go run`, so there is nothing to install.

### End-to-end test

`test/e2e` drives a real Caravan agent through its HTTP API against a real Nomad: it
configures the cluster and an application, syncs, rolls back and deletes. It needs a
**disposable** Nomad dev agent with the `raw_exec` driver; the address goes in
`CARAVAN_E2E_NOMAD_ADDR` (never `NOMAD_ADDR`, so a real cluster is never used by mistake):

```sh
nomad agent -dev -config test/e2e/nomad.hcl     # in another terminal
CARAVAN_E2E_NOMAD_ADDR=http://127.0.0.1:4646 make e2e
```

With ACLs enabled, also set `CARAVAN_E2E_NOMAD_TOKEN` (a token with
`deploy/nomad/caravan.policy.hcl`, to check that the policy is enough) and
`CARAVAN_E2E_NOMAD_MANAGEMENT_TOKEN`.

CI runs it on every pull request with two Nomad versions.

### Container

```sh
docker build -t caravan:dev .
docker run --rm -p 9090:9090 -v caravan-dev:/data caravan:dev
```

To work on the web UI with hot reload, keep an agent running on port 9090 and run:

```sh
make dev     # opens Vite on http://localhost:5173, proxying /api to the agent
```

## Project layout

| Path | Contents |
|---|---|
| `cmd/caravan` | The `caravan` binary: agent and CLI |
| `internal/config` | Configuration parsing and validation, for the file and for the web UI |
| `internal/store` | Configuration edited in the web UI, with encrypted secrets, and the API token |
| `internal/agent` | Runs the controller and applies configuration changes live |
| `internal/notify` | Slack, Discord and webhook notifications, commit statuses |
| `internal/metrics` | Prometheus metrics |
| `internal/gitsrc` | Git fetching (drives the `git` CLI) |
| `internal/render` | Turns job files into Nomad jobs |
| `internal/nomadx` | Adapter to the Nomad API |
| `internal/diff`, `internal/health` | Plan diffs and health assessment |
| `internal/ownership` | Records which jobs belong to which application |
| `internal/reconcile` | The reconciliation loop and syncs |
| `internal/server` | HTTP API and UI server of the agent |
| `proto/caravan/v1`, `gen/` | Control plane API (Protobuf, Connect) and its generated code |
| `internal/controlplane` | `caravan server`: clusters, enrolment, the agent gateway |
| `internal/controlplane/db` | PostgreSQL schema (goose migrations), queries (sqlc) |
| `internal/controlplane/pki` | Caravan's certificate authority |
| `internal/agentlink` | The agent's side of the control plane: enrolment, the connection, certificate renewal, the configuration it receives |
| `internal/configpb` | Conversions between the control plane API and the agent's configuration documents |
| `web/src/pages`, `web/src/components/caravan` | Web UI pages and Caravan components (React, TypeScript, Tailwind CSS) |
| `web/src/components/base`, `web/src/styles` | [BoardUI](https://github.com/BoardUI/boardui) components and design tokens |
| `site` | The website and its documentation. `make site` builds it into `dist/site`; each page of the docs is a file in `site/docs/pages`, listed in `site/docs/nav.json` |
| `test/e2e` | End-to-end test against a real Nomad |
| `docs/design` | Design documents |

## Guidelines

- **Keep changes focused.** One pull request should do one thing.
- **Add tests** for new behavior and bug fixes. The reconciliation logic is tested with an
  in-memory Nomad (`internal/reconcile/fake_test.go`).
- **Write for users.** Error messages and UI text should say what happened and what to do next,
  in plain words.
- **Do not import the main `github.com/hashicorp/nomad` module.** Only `github.com/hashicorp/nomad/api`
  (MPL-2.0) may be used; the main module is not under an open-source license compatible with Caravan.
- Go code is formatted with `gofmt`. The UI is type-checked with `tsc`.
- In the UI, use the design tokens (`text-text-secondary`, `bg-background-full`, `border-separator-border`,
  `text-ok`, `text-error`…) rather than raw colours, so every theme keeps working. Each status shows an
  icon and a word, never a colour alone.
- To add a BoardUI component, run `BOARDUI_TELEMETRY_DISABLED=1 npx boardui@latest add <name>` in `web/`,
  and remove the `AGENTS.md` and `.cursor/` files it creates.

## Commits and pull requests

- Write commit messages in the imperative mood, following [Conventional Commits](https://www.conventionalcommits.org/)
  when it fits: `fix(sync): retry the plan after a check-and-set conflict`.
- Sign off your commits to certify the [Developer Certificate of Origin](https://developercertificate.org/):
  `git commit -s`. This adds a `Signed-off-by` line with your name and email.
- Make sure `make test lint` passes, then open a pull request and fill in the template.
- A maintainer will review your pull request. Please be patient and responsive to feedback.

## License

By contributing, you agree that your contributions are licensed under the
[Apache License 2.0](LICENSE).
