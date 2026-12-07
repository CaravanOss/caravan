# Instructions for coding agents

Caravan is GitOps for Nomad: a Go agent (`cmd/caravan`, `internal/`) with a React web
UI (`web/`) embedded in the binary. Read [CONTRIBUTING.md](CONTRIBUTING.md) for the
project layout, the development setup and the code guidelines; they apply to agents too.

## Before you commit

- Run `make test lint` and fix what fails. For UI-only changes, `npm run typecheck`
  and `npm run build` in `web/` are the minimum.
- Commit only files that belong to the change. Check `git status` and `git diff --staged`
  before every commit.
- Never commit local state or secrets: `caravan.hcl` and `.caravan/` at the root,
  `.env` files, tokens, `bin/`, `internal/ui/dist/` (except `.gitkeep`), `node_modules/`.
  If one shows up in `git status`, add it to `.gitignore` rather than committing it.

## Branches

- Never commit directly to `main`. Work on a branch named after the change, with a type
  prefix: `feat/map-view`, `fix/sync-retry`, `docs/install`, `chore/deps`.
- Keep a branch focused on one thing. Rebase it on `main` rather than merging `main` into it.
- Never rewrite history that is already pushed (`push --force`, `rebase`, `commit --amend`
  on pushed commits) unless the maintainer asks for it, and then only with
  `--force-with-lease`. Never force-push `main` on your own.
- Do not push, open a pull request, merge or tag a release unless asked to.

## Commit messages

Follow [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(<optional scope>): <summary in the imperative, lower case, no final period>

<body: what changed and why, wrapped at 72 columns>

Signed-off-by: <the maintainer's name and email, added by git commit -s>
```

- Types: `feat`, `fix`, `docs`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`.
  Scopes are areas of the code: `web`, `agent`, `sync`, `site`, `cli`…
- The summary fits in about 60 characters and says what the commit does:
  `fix(sync): retry the plan after a check-and-set conflict`.
- The body explains the reason and the effect for users, not a list of edited files.
- One logical change per commit. Split unrelated changes into separate commits.
- Sign off every commit with `git commit -s` (Developer Certificate of Origin).
- Mark breaking changes with `!` after the type and a `BREAKING CHANGE:` footer.

## Attribution

Commits and pull requests are authored by the maintainer alone.

- **Never** add a `Co-Authored-By` trailer for Claude or any other AI assistant.
- **Never** add "Generated with Claude Code" or a similar line or emoji to commit messages,
  pull request titles or descriptions, issues, comments, release notes or code.
- The only trailer is the `Signed-off-by` line written by `git commit -s`.

## Pull requests

- The title follows the same Conventional Commits format as a commit summary.
- Fill in `.github/PULL_REQUEST_TEMPLATE.md`: what changed, why, and how it was tested.
  Add screenshots for UI changes.
- Update `CHANGELOG.md` and the docs when users are affected.
