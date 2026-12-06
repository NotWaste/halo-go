# Security Policy

## Supported versions

Only the latest release receives security fixes.

## Reporting a vulnerability

Please **do not open a public issue** for security problems. Use GitHub's
[private vulnerability reporting](../../security/advisories/new) for this repository and include:

- the affected version or commit,
- steps or a request that reproduces the issue,
- the impact you observed.

You should receive an answer within 7 days. Please allow time for a fix before disclosing publicly.

## Deployment recommendations

- Put halo-go behind a TLS-terminating reverse proxy and keep it bound to loopback (`127.0.0.1`).
- Set `HALO_ADMIN_HOST` so the admin console lives on its own host name; scripts on public pages
  (analytics snippets, embedded HTML) then cannot reach the admin token.
- Use a database account limited to the Halo schema and enable `HALO_DB_TLS=true` when the database
  is reached over an untrusted network.
- Set a random `HALO_SECRET` (`openssl rand -hex 32`) and keep `.env` out of version control.
- Do not log the path of `/api/admin/refresh/…` requests at the proxy (it carries a refresh token).
- Files under `upload/` are public by URL; do not upload private documents as attachments.
