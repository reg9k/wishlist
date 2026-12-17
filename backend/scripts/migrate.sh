#!/usr/bin/env bash
# Apply sql/*.sql migrations in order, recording them in schema_migrations.
# Usage: scripts/migrate.sh <pg_container> <database>
set -euo pipefail
cd "$(dirname "$0")/.."
CONTAINER="${1:?usage: scripts/migrate.sh <pg_container> <database>}"
DB="${2:?usage: scripts/migrate.sh <pg_container> <database>}"
q() { docker exec "$CONTAINER" psql -v ON_ERROR_STOP=1 -U postgres -d "$DB" -q "$@"; }
q -c "CREATE TABLE IF NOT EXISTS schema_migrations(version text primary key, applied_at timestamptz not null default now());"
for f in sql/*.sql; do
  v="$(basename "$f")"
  if [ "$(docker exec "$CONTAINER" psql -U postgres -d "$DB" -tAc "select 1 from schema_migrations where version='$v'")" = "1" ]; then
    echo "skip $v"; continue
  fi
  echo "apply $v"
  docker exec -i "$CONTAINER" psql -v ON_ERROR_STOP=1 -U postgres -d "$DB" -q -f - < "$f"
  q -c "insert into schema_migrations(version) values ('$v') on conflict do nothing;"
done
