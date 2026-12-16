#!/usr/bin/env bash
# Start a local Stellar network (stellar-core, Stellar RPC, friendbot) for the spike and
# print what the notes must record: the image digest and the protocol version.
#
# Usage: [PROTOCOL=<n>] spike/quickstart.sh [start|stop]
# The network is local only. Its passphrase is "Standalone Network ; February 2017".
# PROTOCOL upgrades the network to that protocol instead of the image default. Use it to
# capture ledgers an older reader can decode (wallet-backend's Go SDK v0.7.3 cannot decode
# protocol 30 headers).
set -euo pipefail

# Pinned by digest (Sprint 0 spike, 2026-12-15). Change it on purpose only.
IMAGE="stellar/quickstart@sha256:fcf2846f875e21226f3913dd0ef8baf8ab9db89047dc2c65b971837f4423e201"
NAME="ls-quickstart"
PORT="${LS_QUICKSTART_PORT:-8000}"
PROTOCOL="${PROTOCOL:-}"
RPC="http://localhost:${PORT}/rpc"

rpc() {
  curl -sf -X POST "$RPC" -H 'Content-Type: application/json' \
    -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"$1\"}"
}

friendbot_ready() {
  local code
  code=$(curl -s -o /dev/null -w '%{http_code}' "http://localhost:${PORT}/friendbot")
  [[ "$code" != "502" && "$code" != "000" ]]
}

start() {
  if ! docker ps --format '{{.Names}}' | grep -qx "$NAME"; then
    docker run -d --rm --name "$NAME" -p "${PORT}:8000" "$IMAGE" --local --enable core,rpc \
      ${PROTOCOL:+--protocol-version "$PROTOCOL"} >/dev/null
  fi
  echo "waiting for RPC and friendbot at localhost:${PORT} ..." >&2
  for _ in $(seq 1 120); do
    # Friendbot starts after RPC and answers 502 until it is ready.
    if rpc getHealth 2>/dev/null | grep -q '"healthy"' && friendbot_ready; then
      echo "image:    $IMAGE"
      echo "rpc:      $RPC"
      echo "network:  $(rpc getNetwork | sed -E 's/.*"passphrase":"([^"]*)".*/\1/')"
      echo "protocol: $(rpc getLatestLedger | sed -E 's/.*"protocolVersion":([0-9]+).*/\1/')"
      return 0
    fi
    sleep 2
  done
  echo "RPC did not become healthy in 240 s. Last container logs:" >&2
  docker logs --tail 50 "$NAME" >&2
  return 1
}

stop() {
  docker stop "$NAME" >/dev/null 2>&1 || true
}

case "${1:-start}" in
  start) start ;;
  stop) stop ;;
  *) echo "usage: $0 [start|stop]" >&2; exit 2 ;;
esac
