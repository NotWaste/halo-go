# Deployment

halo-go is meant to run in Docker behind a TLS-terminating reverse proxy. It needs an existing Halo 1.x
MySQL/MariaDB database and the Halo work directory (for `upload/`).

## 1. Prepare

```bash
git clone https://github.com/NotWaste/halo-go.git && cd halo-go
cp .env.example .env
openssl rand -hex 32            # paste into HALO_SECRET
vi .env                         # database, HALO_ADMIN_HOST, ...
chmod 600 .env
```

`.env` rules (Docker does not use a shell): one `KEY=value` per line, no inline comments, no quotes,
no `$(...)`.

Create a database account limited to the Halo schema instead of using `root`:

```sql
CREATE USER 'halo'@'%' IDENTIFIED BY '<strong password>';
GRANT SELECT, INSERT, UPDATE, DELETE ON halodb.* TO 'halo'@'%';
```

If the database is reached over the internet, enable TLS on the server and set `HALO_DB_TLS=true`, or connect
through a private network / tunnel. Restrict the database port to the blog server with a firewall.

## 2. Data directory

The container runs as uid/gid `65532` with a read-only root filesystem. Mount the Halo work dir at `/data`.
The directory must be traversable by uid 65532 and `upload/` must be writable by it:

```bash
export HALO_DATA=/root/.halo     # or wherever your Halo work dir lives
sudo mkdir -p $HALO_DATA/upload && sudo chown -R 65532:65532 $HALO_DATA/upload
# /root is usually 0700: let uid 65532 traverse the path without opening it to everyone
sudo setfacl -m u:65532:x /root && sudo setfacl -m u:65532:rx $HALO_DATA
# or move the work dir somewhere neutral, e.g. /srv/halo, and set HALO_DATA=/srv/halo
```

Put `HALO_DATA=...` into `.env` as well so every `docker compose` invocation uses it.

## 3. Run

Database elsewhere (managed MySQL/MariaDB, another host, or the Docker host):

```bash
docker compose up -d --build     # build locally
docker compose ps                # STATUS should become "healthy"
curl -s http://127.0.0.1:8090/healthz
```

Using a published image instead: add `HALO_IMAGE=notwaste/halo-go:<version>` to `.env`, then
`docker compose pull && docker compose up -d --no-build`.

Database in Docker on the same VPS: put your Halo dump into `initdb/` and add the MariaDB override. The dump is
imported once into an empty volume, MariaDB sits on an internal network, and halo-go waits until it is healthy:

```bash
cp /path/to/halodb.sql initdb/
docker compose -f compose.yaml -f compose.mariadb.yaml up -d --build
```

Use the same `-f` options for every later `docker compose` command (or set
`COMPOSE_FILE=compose.yaml:compose.mariadb.yaml` in `.env`).

Without Compose, the equivalent of Halo's classic one-liner is:

```bash
docker run -d --name halo-go --restart unless-stopped \
  --env-file .env -e HALO_ADDR=:8090 -e HALO_WORK_DIR=/data \
  -p 127.0.0.1:8090:8090 -v /root/.halo:/data \
  --read-only --tmpfs /tmp:size=128m,noexec,nosuid --cap-drop ALL --security-opt no-new-privileges:true \
  --memory 300m --pids-limit 200 --stop-timeout 30 \
  notwaste/halo-go:latest
```

With plain `docker run` the container sits on Docker's default bridge; set `HALO_TRUSTED_PROXIES` to that
network's gateway (`docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}'`, usually `172.17.0.1`).

Docker's restart policy keeps the service running and starts it on boot; no systemd unit is needed.

## 4. Reverse proxy (OpenResty / Nginx)

```nginx
# public blog
server {
    listen 443 ssl http2;
    server_name blog.example.com;
    # ssl_certificate ...;

    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    client_max_body_size 100m;

    location = /healthz { return 404; }          # health checks stay internal
    location / {
        proxy_pass http://127.0.0.1:8090;
        proxy_set_header Host              blog.example.com;
        proxy_set_header X-Forwarded-For   $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}

# admin console on its own host name (set HALO_ADMIN_HOST=admin.example.com)
server {
    listen 443 ssl http2;
    server_name admin.example.com;
    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    client_max_body_size 100m;

    location = /healthz { return 404; }
    # the refresh token is part of this path: keep it out of access logs
    location ^~ /api/admin/refresh/ {
        access_log off;
        proxy_pass http://127.0.0.1:8090;
        proxy_set_header Host              admin.example.com;
        proxy_set_header X-Forwarded-For   $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
    location / {
        proxy_pass http://127.0.0.1:8090;
        proxy_set_header Host              admin.example.com;
        proxy_set_header X-Forwarded-For   $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}

server {
    listen 80;
    server_name blog.example.com;
    return 301 https://blog.example.com$request_uri;
}
server {
    listen 80;
    server_name admin.example.com;
    return 301 https://admin.example.com$request_uri;
}
# everything else (unknown Host headers, IP scans)
server {
    listen 80 default_server;
    listen 443 ssl default_server;
    ssl_reject_handshake on;                    # nginx >= 1.19.4 / recent OpenResty
    return 444;
}
```

Why these settings matter:

- `Host` is pinned per server block, so a request line like `GET http://admin.example.com/...` sent to the blog
  server cannot reach the admin (nginx's `$host` would take the host from such a request line).
- `X-Forwarded-For $remote_addr` replaces whatever the client sent, giving halo-go the real client IP for rate
  limits. `compose.yaml` trusts only the gateway of its fixed network (`172.31.254.1`), which is where the host's
  proxy traffic comes from.
- `X-Forwarded-Proto` is needed for HTTPS-only cookies and for the password form of protected posts.
- With `HALO_ADMIN_HOST` set, the admin host serves only the console; the public host never serves it.

## 5. Upgrade

```bash
git pull && docker compose up -d --build                       # local build
docker compose pull && docker compose up -d --no-build         # published image (HALO_IMAGE in .env)
```

Add `-f compose.yaml -f compose.mariadb.yaml` (or `COMPOSE_FILE`) if you use the MariaDB override.
The database schema is never altered by halo-go.

## 6. Backup

```bash
mysqldump -h "$DB_HOST" -P "$DB_PORT" -u "$DB_USER" -p --single-transaction --default-character-set=utf8mb4 halodb > halodb.sql
tar czf upload.tgz -C "$HALO_DATA" upload
```

## 7. Publishing images to Docker Hub

Manual multi-arch build:

```bash
docker login
docker buildx create --use --name halo-builder   # once
docker buildx build --platform linux/amd64,linux/arm64 \
  --build-arg VERSION=v1.0.0 \
  -t notwaste/halo-go:v1.0.0 -t notwaste/halo-go:latest --push .
```

Automated: `.github/workflows/release.yml` builds and pushes `linux/amd64` and `linux/arm64` images when a tag
`v*` is pushed. In the GitHub repository settings add:

- secret `DOCKERHUB_USERNAME`
- secret `DOCKERHUB_TOKEN` (a Docker Hub access token with read/write scope, not your password)

then `git tag v1.0.0 && git push origin v1.0.0`.
