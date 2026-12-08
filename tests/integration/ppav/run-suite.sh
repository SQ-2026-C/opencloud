#!/usr/bin/env bash
# Runs one suite of the postprocessing <-> NATS <-> antivirus integration tests.
#
#   tests/integration/ppav/run-suite.sh Top|Bottom|Full
#
# It starts a fresh, empty NATS server with JetStream on a random free port (the same
# nats-server version OpenCloud embeds, see go.mod), runs the suite against it and stops
# it. ClamAV must already be reachable at PPAV_CLAMAV_ADDR (the CI job starts it as a
# service container). Each suite gets its own NATS, so the suites do not see each other's
# messages or durable consumers.
set -euo pipefail

SUITE="${1:?usage: $0 Top|Bottom|Full}"
ROOT="$(cd "$(dirname "$0")/../../.." && pwd)"
cd "$ROOT"

NATS_VERSION="$(awk '$1 == "github.com/nats-io/nats-server/v2" {print $2}' go.mod | tr -d '\r')"
if ! command -v nats-server >/dev/null 2>&1; then
  echo "::group::install nats-server ${NATS_VERSION}"
  (cd /tmp && GOFLAGS= go install "github.com/nats-io/nats-server/v2@${NATS_VERSION}")
  echo "::endgroup::"
fi
NATS_BIN="$(command -v nats-server || echo "$(go env GOPATH)/bin/nats-server")"

NATS_DIR="$(mktemp -d)"
"$NATS_BIN" -js -a 127.0.0.1 -p -1 -sd "$NATS_DIR/store" --ports_file_dir "$NATS_DIR" >"$NATS_DIR/nats.log" 2>&1 &
NATS_PID=$!
trap 'kill "$NATS_PID" 2>/dev/null || true; rm -rf "$NATS_DIR"' EXIT

# the ports file tells which random port NATS took
for _ in $(seq 1 50); do
  PORTS_FILE="$(ls "$NATS_DIR"/*.ports 2>/dev/null | head -n1 || true)"
  [ -n "$PORTS_FILE" ] && break
  sleep 0.2
done
if [ -z "${PORTS_FILE:-}" ]; then
  echo "NATS did not start:"; cat "$NATS_DIR/nats.log"; exit 1
fi
PPAV_NATS_ADDR="$(grep -o 'nats://[^"]*' "$PORTS_FILE" | head -n1 | sed 's#nats://##')"
export PPAV_NATS_ADDR
echo "NATS ${NATS_VERSION} with JetStream at ${PPAV_NATS_ADDR}"
echo "ClamAV at ${PPAV_CLAMAV_ADDR:-<not set>}"

set +e
go test -tags integration -count=1 -timeout 20m -v -run "^Test${SUITE}\$" ./tests/integration/ppav/ 2>&1 | tee "$NATS_DIR/go-test.log"
STATUS=${PIPESTATUS[0]}
set -e

echo
echo "================ verdicts: suite ${SUITE} ================"
grep -E -e '--- (PASS|FAIL|SKIP)' "$NATS_DIR/go-test.log" | sed 's/^ *//' || true
echo "=========================================================="
exit "$STATUS"
