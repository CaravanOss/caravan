# Security policy

## Supported versions

Ward is in early development. Security fixes are made on the `main` branch and in
the latest release.

## Reporting a vulnerability

**Please do not report security vulnerabilities in public issues.**

Report them privately through GitHub:
[**Report a vulnerability**](https://github.com/Ward-Oss/ward/security/advisories/new)
(Security tab → *Report a vulnerability*).

Please include:

- a description of the problem and its impact,
- the steps or a proof of concept to reproduce it,
- the Ward version or commit, and the Nomad version.

We will acknowledge your report within a few days, keep you informed of the progress,
and credit you in the advisory unless you prefer to stay anonymous.

## Scope

Ward handles credentials (Nomad tokens, Git credentials) and can change what runs in
your clusters. Issues of particular interest include authentication bypasses on the API
or webhooks, leaks of credentials in logs, the UI or the API, and ways to make Ward deploy
or delete jobs outside the configured applications.
