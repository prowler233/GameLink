#!/usr/bin/env bash
set -Eeuo pipefail

: "${MYSQL_ROOT_PASSWORD:?MYSQL_ROOT_PASSWORD is required}"
: "${MYSQL_PASSWORD:?MYSQL_PASSWORD is required}"
: "${REDIS_PASSWORD:?REDIS_PASSWORD is required}"
: "${JWT_SECRET:?JWT_SECRET is required}"
export MYSQL_DATABASE="${MYSQL_DATABASE:-gamelink}"
export MYSQL_USER="${MYSQL_USER:-gamelink}"
export MYSQL_DSN="${MYSQL_DSN:-${MYSQL_USER}:${MYSQL_PASSWORD}@tcp(127.0.0.1:3306)/${MYSQL_DATABASE}?charset=utf8mb4&parseTime=true&loc=UTC}"
export REDIS_ADDR=127.0.0.1:6379
export WEB_DIR=/app/web

pids=()
shutdown() {
    trap - EXIT TERM INT
    echo '[GameLink] stopping application, Redis and MySQL'
    for pid in "${pids[@]}"; do kill -TERM "$pid" 2>/dev/null || true; done
    for pid in "${pids[@]}"; do wait "$pid" 2>/dev/null || true; done
}
trap shutdown EXIT
trap 'exit 0' TERM INT

echo '[GameLink] starting MySQL'
/usr/local/bin/docker-entrypoint.sh mysqld --bind-address=127.0.0.1 --mysqlx-bind-address=127.0.0.1 &
pids+=("$!")

mkdir -p /data
chown mysql:mysql /data
loader=(/opt/redis/ld-musl-*.so.1)
echo '[GameLink] starting Redis'
gosu mysql "${loader[0]}" --library-path /opt/redis /opt/redis/redis-server \
    --bind 127.0.0.1 --port 6379 --appendonly yes --dir /data --requirepass "$REDIS_PASSWORD" &
pids+=("$!")

mysql_ready=false
for ((attempt=0; attempt<120; attempt++)); do
    if ! kill -0 "${pids[0]}" 2>/dev/null || ! kill -0 "${pids[1]}" 2>/dev/null; then
        echo '[GameLink] a database process stopped during startup' >&2
        exit 1
    fi
    if MYSQL_PWD="$MYSQL_PASSWORD" mysql --protocol=TCP -h127.0.0.1 -u"$MYSQL_USER" \
        --connect-timeout=2 -D"$MYSQL_DATABASE" -Nse 'SELECT 1' >/dev/null 2>&1; then
        mysql_ready=true
        break
    fi
    sleep 1
done
if [[ "$mysql_ready" != true ]]; then echo '[GameLink] MySQL startup timed out' >&2; exit 1; fi

echo '[GameLink] starting web UI and Go API on port 8080'
gosu mysql /app/gamelink &
pids+=("$!")

# A child failure restarts the whole container instead of leaving half an app.
if wait -n "${pids[@]}"; then
    echo '[GameLink] a child process exited unexpectedly' >&2
    exit 1
else
    exit "$?"
fi
