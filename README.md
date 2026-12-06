# halo-go

A lightweight Go rewrite of the [Halo 1.6](https://github.com/halo-dev/halo/tree/release-1.6) blog.
It runs on the **same database**, renders the **default anatole theme** and ships the **original halo-admin 1.6 console**,
using ~20–30 MB of RAM instead of the 700 MB+ a Halo 1.x JVM needs — comfortable on a 1 vCPU / 1 GB VPS.

[中文说明](README.zh-CN.md)

## Why

Halo 1.x is a pleasant blog, but its Spring Boot runtime is heavy for small servers. halo-go keeps what a personal
blog actually uses — posts, pages, categories, tags, attachments, menus, links, feeds and the admin console — and
reimplements it as a single static Go binary.

| | Halo 1.6 (JVM) | halo-go |
|---|---|---|
| Resident memory | 700–800 MB | 20–30 MB |
| Docker image | ~300 MB | ~60 MB (distroless, non-root) |
| Database | MySQL / MariaDB / H2 | MySQL / MariaDB (same schema, no migration) |

## Features

- Front end: home, posts, pages (`/s/{slug}`), archives, categories, tags, links, gallery, search, RSS/Atom,
  sitemap (XML/HTML), robots.txt, password-protected posts and categories — rendered with the anatole theme.
- Admin: the unmodified halo-admin 1.6.1 SPA at `/admin` — writing and publishing posts, drafts and revisions,
  pages, categories, tags, attachments (local storage with thumbnails), menus, links, blog options, theme settings,
  profile and password.
- Data compatibility: reads and writes the Halo 1.6 schema exactly as Halo does (including the
  `content_patch_logs` revision chain), so you can switch between Halo and halo-go in both directions.
- Hardened defaults: read-only DB mode, admin host isolation, CSP for the console, per-client rate limits,
  signed unlock cookies, non-root distroless image.

Not included: comments, journals, photo management, theme store/editing, backups/migrations, plugins, 2FA,
cloud object storage uploads (existing remote attachments still display).

## Quick start (Docker)

```bash
git clone https://github.com/NotWaste/halo-go.git && cd halo-go
cp .env.example .env            # set HALO_DB_*, HALO_SECRET (openssl rand -hex 32)
# the work dir (HALO_DATA, default /root/.halo) must be traversable and upload/ writable by uid 65532,
# see docs/deployment.md#2-data-directory
docker compose up -d --build    # listens on 127.0.0.1:8090; put a reverse proxy with TLS in front
```

Database on the same VPS? Drop your Halo dump into `initdb/` and run
`docker compose -f compose.yaml -f compose.mariadb.yaml up -d --build` (MariaDB 10.11, imported on first start).
Docker's restart policy handles supervision and boot; no systemd unit is required.

Then open `https://your-domain/` and `https://your-domain/admin` (or your `HALO_ADMIN_HOST`). Log in with your
existing Halo account. halo-go expects an existing Halo 1.x database; it does not run the installer.

See [docs/deployment.md](docs/deployment.md) for the reverse-proxy configuration, upgrades and backups, and
[docs/migrate-from-halo-1.6.md](docs/migrate-from-halo-1.6.md) for switching a running Halo site over.

## Configuration

All settings come from environment variables (`HALO_*`) or an optional `config.toml`
(see [config.example.toml](config.example.toml) and [.env.example](.env.example)).

| Variable | Default | Description |
|---|---|---|
| `HALO_ADDR` | `127.0.0.1:8091` (`:8090` in the image) | listen address |
| `HALO_WORK_DIR` | `~/.halo` (`/data` in the image) | Halo work dir; attachments in `upload/` |
| `HALO_DB_HOST` / `PORT` / `NAME` / `USER` / `PASSWORD` | `127.0.0.1` / `3306` / `halodb` / `root` / – | database |
| `HALO_DB_TLS` | `false` | `true` (verify), `skip-verify` |
| `HALO_DB_READ_ONLY` | `true` | connection-level read-only; set `false` to allow admin writes |
| `HALO_DB_TIMEZONE` | `Asia/Shanghai` | time zone the existing data was written in |
| `HALO_SECRET` | random per start | ≥ 32 bytes; signs protected-post unlock cookies |
| `HALO_ADMIN_HOST` | – | serve the admin only on this host name |
| `HALO_TRUSTED_PROXIES` | `127.0.0.1,::1` (compose adds its network gateway) | reverse proxies whose `X-Forwarded-*` headers are trusted |
| `HALO_SECURE_COOKIES` | `false` | force `Secure` on cookies (also set automatically behind HTTPS) |
| `HALO_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

## Building from source

```bash
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/halo ./cmd/halo
docker build -t halo-go .
```

Requires Go 1.26.11 or newer.

## Security

Please report vulnerabilities privately, see [SECURITY.md](SECURITY.md).

## License

halo-go is licensed under the [GNU General Public License v3.0](LICENSE). It bundles the compiled
halo-admin console (GPL-3.0) and the anatole theme from the Halo project; see [NOTICE](NOTICE) for
third-party components and attributions. halo-go is an independent project and is not affiliated with or
endorsed by the Halo team.
