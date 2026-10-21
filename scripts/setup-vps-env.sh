#!/usr/bin/env bash
# Fresh installation only. Never regenerate an existing installation's secrets.
set -euo pipefail
umask 077

if [[ $# -ne 1 ]]; then
  printf 'Usage: bash scripts/setup-vps-env.sh example.ru\n' >&2
  exit 1
fi

domain=${1,,}
if [[ ${#domain} -gt 253 || ! $domain =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$ ]]; then
  printf 'Use a bare DNS domain, without https://, port or path.\n' >&2
  exit 1
fi
command -v openssl >/dev/null || { printf 'Install openssl first.\n' >&2; exit 1; }

root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
target="$root/.env"
if [[ -e $target || -L $target ]]; then
  printf 'Refusing to overwrite .env. Preserve the existing database and session secrets.\n' >&2
  exit 1
fi

temporary=$(mktemp "$root/.env.vps.XXXXXX")
trap 'rm -f -- "$temporary"' EXIT
database_password=$(openssl rand -hex 24)
session_secret=$(openssl rand -hex 32)
cat > "$temporary" <<EOF
# Fresh VPS configuration. Keep private and back up securely; never commit.
POSTGRES_PASSWORD=$database_password
SESSION_SECRET=$session_secret
APP_DOMAIN=$domain
PUBLIC_ORIGIN=https://$domain
COOKIE_SECURE=true
PRIVACY_JOURNAL_DIR=/var/lib/shawarma/privacy-journal
ORDER_RETENTION_DAYS=0
TELEGRAM_ENABLED=false
EOF
chmod 600 "$temporary"
# A hard link fails if another process created .env; never replace its secrets.
ln -- "$temporary" "$target"
unset database_password session_secret
printf 'Created .env with fresh secrets and HTTPS settings. No services were started.\n'
printf 'Telegram remains disabled. Prepare the journal directory before starting the API.\n'
