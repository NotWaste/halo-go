# Verification scripts

Tools used to check halo-go against a running Halo 1.6.1 on disposable copies of the same database.
They are development aids, not needed to run halo-go.

| Script | Purpose |
|---|---|
| `compare.py LEGACY_URL GO_URL path...` | semantic HTML/XML comparison of front-end pages |
| `actions.py BASE OUT.json` | admin write scenario for posts and pages (create, draft, publish, status, delete) |
| `actions3c.py BASE OUT.json [--tags]` | admin write scenario for categories, menus, links, options, theme settings, profile |
| `dbdiff.py DB_A DB_B post_id...` | compare rows written by Halo (DB_A) and halo-go (DB_B), incl. restored patch text |
| `dbdiff3c.py DB_A DB_B` | compare configuration tables |

Environment:

- `HALO_TEST_ADMIN_USER` / `HALO_TEST_ADMIN_PASSWORD`: admin account of the test database.
- `HALO_TEST_DB_CONTAINER` / `HALO_TEST_DB_PASSWORD`: MariaDB container holding both copies (root password).

Typical flow: load the same dump into two databases, point Halo at one and halo-go (with
`HALO_DB_READ_ONLY=false`) at the other, run the same `actions*.py` against both, then `dbdiff*.py`.
Never run the write scenarios against a production database.
