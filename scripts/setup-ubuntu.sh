#!/usr/bin/env bash
# Sets up the Reward Engine demo on Ubuntu 22.04 / 24.04.
#
#   ./scripts/setup-ubuntu.sh            # install MySQL + Redis if missing, create DB, run in a terminal
#   ./scripts/setup-ubuntu.sh --service  # also install as a systemd service behind Nginx
#
# You said MySQL and Redis are already installed: the script detects that and
# only creates the database and user. It needs sudo. It never drops data.
# Override defaults with env vars: DB_NAME, DB_USER, DB_PASS, PORT, BINARY.
set -euo pipefail

DB_NAME="${DB_NAME:-reward_engine}"
DB_USER="${DB_USER:-reward}"
DB_PASS="${DB_PASS:-reward_pass}"
PORT="${PORT:-8080}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BINARY="${BINARY:-}"
SERVICE=false
[[ "${1:-}" == "--service" ]] && SERVICE=true

say() { printf '\n==> %s\n' "$*"; }

say "Checking MySQL and Redis"
if ! command -v mysql >/dev/null 2>&1; then
  say "Installing MySQL 8"
  sudo apt-get update -y && sudo DEBIAN_FRONTEND=noninteractive apt-get install -y mysql-server
fi
if ! command -v redis-server >/dev/null 2>&1; then
  say "Installing Redis"
  sudo apt-get update -y && sudo DEBIAN_FRONTEND=noninteractive apt-get install -y redis-server
fi
sudo systemctl enable --now mysql >/dev/null 2>&1 || sudo service mysql start
sudo systemctl enable --now redis-server >/dev/null 2>&1 || sudo service redis-server start
redis-cli ping | grep -q PONG || { echo "Redis is not answering on 127.0.0.1:6379"; exit 1; }

say "Creating database ${DB_NAME} and user ${DB_USER} (kept if they exist)"
sudo mysql <<SQL
CREATE DATABASE IF NOT EXISTS \`${DB_NAME}\` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS '${DB_USER}'@'localhost' IDENTIFIED BY '${DB_PASS}';
GRANT ALL PRIVILEGES ON \`${DB_NAME}\`.* TO '${DB_USER}'@'localhost';
FLUSH PRIVILEGES;
SQL

say "Finding the binary"
if [[ -z "$BINARY" ]]; then
  case "$(uname -m)" in
    x86_64) BINARY="$ROOT/dist/rewardengine-linux-amd64" ;;
    aarch64|arm64) BINARY="$ROOT/dist/rewardengine-linux-arm64" ;;
  esac
fi
if [[ ! -x "$BINARY" ]]; then
  if command -v go >/dev/null 2>&1; then
    say "Building from source"
    (cd "$ROOT" && CGO_ENABLED=0 go build -trimpath -o dist/rewardengine ./cmd/rewardengine)
    BINARY="$ROOT/dist/rewardengine"
  else
    echo "No prebuilt binary at $BINARY and Go is not installed. Copy dist/ from the release zip."; exit 1
  fi
fi

CONFIG="$ROOT/configs/local-mysql.yaml"
say "Writing $CONFIG"
cat > "$CONFIG" <<YAML
mode: full
server: {addr: ":${PORT}", serveUI: true}
database:
  driver: mysql
  dsn: "${DB_USER}:${DB_PASS}@tcp(127.0.0.1:3306)/${DB_NAME}?parseTime=true&loc=UTC&charset=utf8mb4"
  maxOpenConns: 50
  maxIdleConns: 50
  autoMigrate: true
redis: {enabled: true, addr: "127.0.0.1:6379"}
security: {enabled: false, approvalRequired: true}
engine: {timezone: Asia/Kolkata}
demo: {seed: true}
YAML

"$BINARY" -config "$CONFIG" check

if $SERVICE; then
  say "Installing systemd service and Nginx site"
  sudo id rewardengine >/dev/null 2>&1 || sudo useradd --system --no-create-home --shell /usr/sbin/nologin rewardengine
  sudo mkdir -p /opt/reward-engine /etc/reward-engine
  sudo install -m 0755 "$BINARY" /opt/reward-engine/rewardengine
  sudo install -m 0640 -g rewardengine "$CONFIG" /etc/reward-engine/config.yaml
  sudo chown -R rewardengine:rewardengine /opt/reward-engine
  sudo install -m 0644 "$ROOT/deploy/systemd/reward-engine.service" /etc/systemd/system/reward-engine.service
  sudo systemctl daemon-reload && sudo systemctl enable --now reward-engine
  if ! command -v nginx >/dev/null 2>&1; then sudo DEBIAN_FRONTEND=noninteractive apt-get install -y nginx; fi
  sudo install -m 0644 "$ROOT/deploy/nginx/reward-engine.conf" /etc/nginx/sites-available/reward-engine
  sudo ln -sf /etc/nginx/sites-available/reward-engine /etc/nginx/sites-enabled/reward-engine
  sudo nginx -t && sudo systemctl reload nginx
  say "Running as a service. Dashboard: http://$(hostname -I | awk '{print $1}')/  Logs: journalctl -u reward-engine -f"
else
  say "Starting in this terminal. Dashboard: http://localhost:${PORT}  (Ctrl+C to stop)"
  exec "$BINARY" -config "$CONFIG" serve
fi
