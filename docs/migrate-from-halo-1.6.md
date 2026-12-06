# Migrating a running Halo 1.6 site

halo-go uses the Halo 1.6 schema as-is, so switching is a matter of stopping Halo and starting halo-go on the same
database and work directory. Halo and halo-go can be swapped back and forth; data written by either one is read
correctly by the other (verified against Halo 1.6.1, including the `content_patch_logs` revision chain).

## 0. Back up

```bash
F=halodb-$(date +%F-%H%M).sql
mysqldump -h "$DB_HOST" -P "$DB_PORT" -u "$DB_USER" -p --single-transaction --default-character-set=utf8mb4 halodb > $F.tmp \
  && [ -s $F.tmp ] && mv $F.tmp $F && echo "backup ok: $F"
tar czf halo-upload-$(date +%F-%H%M).tgz -C "$HALO_DATA" upload
```

Continue only after `backup ok`.

## 1. Run halo-go read-only next to Halo

Prepare `.env` as described in [deployment.md](deployment.md), with `HALO_DB_READ_ONLY=true`, and publish halo-go on
a second port so it does not collide with Halo (which usually listens on 8090), e.g. in `compose.yaml`:

```yaml
    ports:
      - "127.0.0.1:8091:8090"
```

```bash
docker compose up -d
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8091/
```

Browse `http://127.0.0.1:8091` through an SSH tunnel or compare pages with
`scripts/verify/compare.py http://127.0.0.1:8090 http://127.0.0.1:8091 / /archives ...`.
In read-only mode halo-go never writes (not even visit counters).

## 2. Switch

1. Make sure your reverse proxy sends `Host`, `X-Forwarded-For` and `X-Forwarded-Proto` (see deployment.md).
2. Back up again, then stop Halo and keep it from starting on boot (`systemctl disable --now halo`, or however
   you started `java -jar halo.jar`).
3. Set `HALO_DB_READ_ONLY=false`, change the published port back to `127.0.0.1:8090:8090`, then
   `docker compose up -d --force-recreate`.
4. Check: home page, a post, `/admin` login (same account), save and publish a draft, upload an image, and unlock a
   protected post over HTTPS.

## Rollback

```bash
docker compose down
systemctl enable --now halo      # or start Halo the way you did before
```

No data restore is needed. Admin sessions are not shared, so log in again after switching.

## Differences from Halo 1.6

- Not implemented: comments, journals, photo management, theme store/editing, backups, plugins, 2FA, object-storage
  uploads. The admin shows empty lists for these.
- List pages beyond the last page return 404 (Halo returned an empty page).
- A post with its own password can only be unlocked with that password (Halo also accepted the category password).
- Fixed Halo bugs: posts whose `create_time` has milliseconds linked to themselves as "previous post"; tags could not
  be created on databases where `tags.slug_name` is `NOT NULL`.
- Admin passwords must be 8–72 bytes (bcrypt limit).
