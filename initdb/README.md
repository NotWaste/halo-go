Put your Halo 1.x database dump here (`*.sql` or `*.sql.gz`) before the first
`docker compose -f compose.yaml -f compose.mariadb.yaml up -d`. It is imported only when the
database volume is empty. Dumps are ignored by git.
