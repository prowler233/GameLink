#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ -f .env ]; then echo '.env already exists; preserved.'; exit 0; fi
umask 077
secret() { openssl rand -hex 32; }
cat > .env <<EOF
MYSQL_ROOT_PASSWORD=$(secret)
MYSQL_PASSWORD=$(secret)
REDIS_PASSWORD=$(secret)
JWT_SECRET=$(secret)
ADMIN_EMAIL=admin@gamelink.local
ADMIN_PASSWORD=$(secret)
APP_ORIGIN=http://localhost:8088
COOKIE_SECURE=false
EOF
echo 'Created .env with random credentials. Read ADMIN_PASSWORD locally for admin login.'
