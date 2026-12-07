# Security policy

## Supported versions

Caravan is in early development. Security fixes are made on the `main` branch and in
the latest release.

## Reporting a vulnerability

**Please do not report security vulnerabilities in public issues.**

Report them privately through GitHub:
[**Report a vulnerability**](https://github.com/CaravanOss/caravan/security/advisories/new)
(Security tab → *Report a vulnerability*).

Please include:

- a description of the problem and its impact,
- the steps or a proof of concept to reproduce it,
- the Caravan version or commit, and the Nomad version.

We will acknowledge your report within a few days, keep you informed of the progress,
and credit you in the advisory unless you prefer to stay anonymous.

## Scope

Caravan handles credentials (Nomad tokens, Git credentials) and can change what runs in
your clusters. Issues of particular interest include authentication bypasses on the API
or webhooks, leaks of credentials in logs, the UI or the API, and ways to make Caravan deploy
or delete jobs outside the configured applications.

## Trust model

Caravan is single-tenant: anyone holding the API token is an administrator of the instance
and can configure cluster connections, repositories (including local `file://` URLs),
outbound notification/webhook URLs, and—if `console` is explicitly enabled—run commands
inside managed tasks. Keep the API token restricted to trusted operators and terminate TLS
in front of Caravan when exposing it over a network.
