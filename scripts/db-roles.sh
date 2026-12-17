#!/usr/bin/env bash
# Ensure a least-privilege application role on a PostgreSQL database.
# Usage: APP_DB_PASSWORD='...' scripts/db-roles.sh <pg_container> <database> <role>
# Idempotent: creates the role if missing, resets its attributes/grants to the minimum:
#   CONNECT on database (PUBLIC loses CONNECT/CREATE/TEMP), USAGE on schema public,
#   SELECT/INSERT/UPDATE/DELETE on all tables and USAGE/SELECT on all sequences,
#   plus matching DEFAULT PRIVILEGES for objects created by postgres.
#   Exception: schema_migrations stays read-only (migration bookkeeping).
# No DDL, no ownership, no TEMP, no superuser/createdb/createrole/replication/bypassrls.
set -euo pipefail

if [ "$#" -ne 3 ]; then
  echo "usage: APP_DB_PASSWORD=... $0 <pg_container> <database> <role>" >&2
  exit 2
fi

CONTAINER="$1"
DB="$2"
ROLE="$3"

case "$ROLE" in
  ''|*[!a-z0-9_]*|[0-9]*) echo "db-roles: invalid role name (expected [a-z_][a-z0-9_]*)" >&2; exit 2 ;;
esac
case "$DB" in
  ''|*[!a-z0-9_]*|[0-9]*) echo "db-roles: invalid database name" >&2; exit 2 ;;
esac
if [ -z "${APP_DB_PASSWORD:-}" ]; then
  echo "db-roles: APP_DB_PASSWORD is required" >&2
  exit 2
fi

docker exec -i -e APP_DB_PASSWORD "$CONTAINER" \
  psql -U postgres -d "$DB" -X -q -v ON_ERROR_STOP=1 -v db="$DB" -v role="$ROLE" <<'SQL'
\getenv app_password APP_DB_PASSWORD

SELECT format('CREATE ROLE %I', :'role')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'role') \gexec

SELECT format(
  'ALTER ROLE %I WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L',
  :'role', :'app_password'
) \gexec

-- Database privileges: only CONNECT for the role; PUBLIC gets nothing.
SELECT format('REVOKE ALL ON DATABASE %I FROM PUBLIC', :'db') \gexec
SELECT format('REVOKE ALL ON DATABASE %I FROM %I', :'db', :'role') \gexec
SELECT format('GRANT CONNECT ON DATABASE %I TO %I', :'db', :'role') \gexec

-- Schema: USAGE only (no CREATE).
REVOKE ALL ON SCHEMA public FROM PUBLIC;
SELECT format('REVOKE ALL ON SCHEMA public FROM %I', :'role') \gexec
SELECT format('GRANT USAGE ON SCHEMA public TO %I', :'role') \gexec

-- Existing tables: DML only (no TRUNCATE/REFERENCES/TRIGGER/ownership).
SELECT format('REVOKE ALL ON ALL TABLES IN SCHEMA public FROM %I', :'role') \gexec
SELECT format('GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO %I', :'role') \gexec

-- schema_migrations is migration bookkeeping (written only by migrate.sh as postgres): read-only for the app.
SELECT format('REVOKE INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER ON TABLE schema_migrations FROM %I', :'role')
WHERE EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
              WHERE n.nspname = 'public' AND c.relname = 'schema_migrations') \gexec

-- Existing sequences: USAGE (nextval/currval) + SELECT only.
SELECT format('REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM %I', :'role') \gexec
SELECT format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO %I', :'role') \gexec

-- Future objects created by postgres (migrations run as postgres): same DML.
SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE postgres IN SCHEMA public REVOKE ALL ON TABLES FROM %I', :'role') \gexec
SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE postgres IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO %I', :'role') \gexec
SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE postgres IN SCHEMA public REVOKE ALL ON SEQUENCES FROM %I', :'role') \gexec
SELECT format('ALTER DEFAULT PRIVILEGES FOR ROLE postgres IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO %I', :'role') \gexec
SQL

echo "db-roles: role '$ROLE' ensured on database '$DB' (container '$CONTAINER')"
