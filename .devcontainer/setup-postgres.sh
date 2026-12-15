#!/usr/bin/env bash
set -euo pipefail

if ! sudo -n pg_ctlcluster 18 main status >/dev/null 2>&1; then
  sudo -n pg_ctlcluster 18 main start
fi

sudo -n -u postgres psql -X --set ON_ERROR_STOP=1 --dbname postgres <<'SQL'
DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'tabiri') THEN
    CREATE ROLE tabiri LOGIN PASSWORD 'tabiri' CREATEDB;
  END IF;
END
$$;

SELECT format('CREATE DATABASE %I OWNER %I', name, 'tabiri')
FROM (VALUES ('tabiri'), ('tabiri_test')) AS databases(name)
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = name)
\gexec

DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'tabiri' AND rolcanlogin AND rolcreatedb) THEN
    RAISE EXCEPTION 'Existing tabiri role must have LOGIN and CREATEDB';
  END IF;
  IF EXISTS (SELECT FROM pg_database WHERE datname IN ('tabiri', 'tabiri_test') AND datdba <> 'tabiri'::regrole) THEN
    RAISE EXCEPTION 'Existing tabiri databases must be owned by the tabiri role';
  END IF;
END
$$;
SQL

for database in tabiri tabiri_test; do
  PGPASSWORD=tabiri psql -X --host 127.0.0.1 --username tabiri \
    --dbname "$database" --no-password --quiet --command 'SELECT 1' >/dev/null
done