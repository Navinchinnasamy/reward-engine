#!/usr/bin/env bash
# Runs the Reward Engine on a Mac (Apple silicon or Intel).
#
#   ./scripts/setup-macos.sh lite   # quickest: SQLite file, nothing to install
#   ./scripts/setup-macos.sh full   # installs MySQL 8 and Redis with Homebrew, then runs in full mode
#
# Full mode needs Homebrew (https://brew.sh). The script never drops data.
set -euo pipefail

MODE="${1:-lite}"
PORT="${PORT:-8080}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
case "$(uname -m)" in
  arm64) BINARY="$ROOT/dist/rewardengine-darwin-arm64" ;;
  *)     BINARY="$ROOT/dist/rewardengine-darwin-amd64" ;;
esac
say() { printf '\n==> %s\n' "$*"; }

if [[ ! -x "$BINARY" ]]; then
  if command -v go >/dev/null 2>&1; then
    (cd "$ROOT" && CGO_ENABLED=0 go build -trimpath -o dist/rewardengine ./cmd/rewardengine)
    BINARY="$ROOT/dist/rewardengine"
  else
    echo "No binary at $BINARY. Use the dist/ folder from the release zip, or install Go (brew install go)."; exit 1
  fi
fi
# Files downloaded through a browser are quarantined by macOS; this clears it for our binary only.
xattr -d com.apple.quarantine "$BINARY" 2>/dev/null || true

if [[ "$MODE" == "lite" ]]; then
  say "Lite mode: data in $ROOT/reward-engine.db. Dashboard: http://localhost:${PORT}"
  cd "$ROOT"
  RE_SERVER_ADDR=":${PORT}" exec "$BINARY" -config configs/lite.yaml serve
fi

command -v brew >/dev/null 2>&1 || { echo "Homebrew is needed for full mode: https://brew.sh"; exit 1; }
say "Installing MySQL 8.4 and Redis with Homebrew (skipped if present)"
brew list mysql@8.4 >/dev/null 2>&1 || brew install mysql@8.4
brew list redis >/dev/null 2>&1 || brew install redis
brew services start mysql@8.4
brew services start redis
MYSQL="$(brew --prefix mysql@8.4)/bin/mysql"

say "Waiting for MySQL"
for _ in $(seq 1 30); do "$MYSQL" -uroot -e "select 1" >/dev/null 2>&1 && break; sleep 1; done

say "Creating database reward_engine and user reward (kept if they exist)"
"$MYSQL" -uroot <<'SQL'
CREATE DATABASE IF NOT EXISTS reward_engine CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'reward'@'localhost' IDENTIFIED BY 'reward_pass';
GRANT ALL PRIVILEGES ON reward_engine.* TO 'reward'@'localhost';
FLUSH PRIVILEGES;
SQL

say "Starting in full mode. Dashboard: http://localhost:${PORT}  (Ctrl+C to stop)"
cd "$ROOT"
RE_SERVER_ADDR=":${PORT}" RE_SECURITY_ENABLED=false RE_SEED_DEMO=true exec "$BINARY" -config configs/mysql.yaml serve
