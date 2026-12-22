#!/bin/sh
# Run the actual server against disposable storage. Never inherit an operator's
# DB, device trust settings, staging directory or signing secret.
set -eu
cd "$(dirname "$0")/../.."
root="$(mktemp -d "${TMPDIR:-/tmp}/nch-e2e.XXXXXX")"
pid=""
database=""
driver=sqlite
dsn=""
socket="${NCH_E2E_MYSQL_SOCKET:-}"
mysql_admin() {
  mysql --no-defaults --protocol=socket --socket="$socket" -uroot -e "$1"
}
cleanup() {
  trap - EXIT INT TERM
  if [ -n "$pid" ]; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
  if [ -n "$database" ]; then mysql_admin "DROP DATABASE $database"; fi
  # Optional route coverage. Keep only method, status and path, with no
  # credentials, request bodies, query strings, or application log output.
  if [ -n "${NCH_E2E_ROUTES:-}" ] && [ -f "$root/api.log" ]; then
    awk -F'|' '/^\[GIN\].*\/api\/v1\// {
      split($5,a," "); gsub(/"/,"",a[2]); sub(/\?.*/, "",a[2])
      gsub(/[[:space:]]/,"",$2); print a[1], $2, a[2]
    }' "$root/api.log" | sort -u > "$NCH_E2E_ROUTES"
  fi
  rm -rf "$root"
}
trap cleanup EXIT
trap 'exit 0' INT TERM
go build -buildvcs=false -o "$root/server" ./cmd/api
if [ -n "$socket" ]; then
  [ -S "$socket" ] || { echo 'Expected a disposable MySQL server socket' >&2; exit 1; }
  testdb="nch_e2e_$(openssl rand -hex 8)"
  mysql_admin "CREATE DATABASE $testdb CHARACTER SET utf8mb4"
  database="$testdb"
  driver=mysql
  dsn="root@unix($socket)/$database?loc=UTC&charset=utf8mb4"
fi
env -i PATH="$PATH" HOME="$HOME" TZ="${NCH_E2E_SERVER_TZ:-UTC}" \
  NCH_AUTO_MIGRATE=true NCH_CONFIG_PATH=configs/config.e2e.yaml \
  NCH_DATA_DIR="$root" NCH_DATABASE_DRIVER="$driver" NCH_MYSQL_DSN="$dsn" \
  NCH_SFTP_HOST_KEY_PATH="$root/sftp/host_key" NCH_SFTP_STAGING_DIR="$root/sftp" \
  NCH_ADMIN_PASSWORD="$NCH_ADMIN_PASSWORD" \
  "$root/server" > "$root/api.log" 2>&1 &
pid=$!
wait "$pid"
