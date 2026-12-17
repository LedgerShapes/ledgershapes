#!/usr/bin/env bash
# Replay one spike entry into one wallet-backend ref, offline, and report what happened.
#
#   spike/replay.sh <ref> <entry-dir> [deadline-seconds]
#
# Needs the image ls-wallet-backend:<ref> (spike/README.md shows how to build it).
#
# Layout: wallet-backend and Postgres sit on an internal Docker network with no route out.
# The object store sits on that network and on the default bridge, so the host can write
# the lake. Everything is removed at the end. Logs and query output are kept in $OUT.
#
# Verdicts:
#   reached  the ingest cursor reached the entry's last ledger
#   halted   the cursor stopped before it and the ingest process kept restarting
#   stuck    neither by the deadline
#   no-start the ingest process kept restarting before it began ingesting (a config error)
set -euo pipefail

REF=${1:?usage: replay.sh <ref> <entry-dir> [deadline-seconds]}
ENTRY=${2:?usage: replay.sh <ref> <entry-dir> [deadline-seconds]}
DEADLINE=${3:-120}

# Images pinned by digest. TimescaleDB is the one wallet-backend's docker-compose.yaml names
# (2.28.2-pg17). SeaweedFS is the S3 store wallet-backend's own integration tests use (4.46).
PG_IMAGE="timescale/timescaledb@sha256:909e2c7577c074517c8936b6d8799294b33f25fb5bad978a2199250665f1ce1a"
S3_IMAGE="chrislusf/seaweedfs@sha256:08d516132314207d10c8e37cbffc1f32b147d870169688734cc61c6231625b62"
WB_IMAGE="ls-wallet-backend:$REF"

BUCKET=ledgers
S3_PORT=8333
# Local-only credentials. SeaweedFS runs without S3 auth, but the AWS SDK will not sign
# requests without some credentials.
export AWS_ACCESS_KEY_ID=ledgershapes AWS_SECRET_ACCESS_KEY=ledgershapes AWS_REGION=us-east-1

ID=$(jq -r .id "$ENTRY/entry.json")
PASSPHRASE=$(jq -r .source.network_passphrase "$ENTRY/entry.json")
FIRST=$(jq -r .ledgers.first "$ENTRY/entry.json")
LAST=$(jq -r .ledgers.last "$ENTRY/entry.json")
FOCUS=$(jq -r .ledgers.focus "$ENTRY/entry.json")

RUN="lsr-$REF-$(date +%s)"
NET="$RUN-net"
OUT=${OUT:-spike/replay-out/$RUN}
DB_URL="postgres://postgres@$RUN-db:5432/wallet-backend?sslmode=disable"
mkdir -p "$OUT"

T0=$(date +%s)
step() { printf '[%4ss] %s\n' "$(( $(date +%s) - T0 ))" "$*"; }

cleanup() {
  docker logs "$RUN-ingest" > "$OUT/ingest.log" 2>&1 || true
  docker rm -f "$RUN-ingest" "$RUN-db" "$RUN-s3" > /dev/null 2>&1 || true
  docker network rm "$NET" > /dev/null 2>&1 || true
}
trap cleanup EXIT

psql() { docker exec "$RUN-db" psql -U postgres -d wallet-backend -At "$@"; }
cursor() { psql -c "SELECT value FROM ingest_store WHERE key = 'latest_ingest_ledger'" 2>/dev/null || echo 0; }

# wait_for <what> <command...>: retry the command once a second for up to 90 s.
wait_for() {
  local what=$1; shift
  for _ in $(seq 90); do "$@" > /dev/null 2>&1 && return 0; sleep 1; done
  echo "timed out waiting for $what" >&2; exit 1
}

docker image inspect "$WB_IMAGE" > /dev/null || { echo "missing image $WB_IMAGE" >&2; exit 1; }
step "$ID  ledgers $FIRST..$LAST  focus $FOCUS  into $WB_IMAGE  ($RUN)"

# 1. Containers: object store and Postgres, on a network with no route out. The object store
# starts on the default bridge, so its published port works, then joins the internal network.
docker network create --internal "$NET" > /dev/null
docker run -d --name "$RUN-s3" -p "127.0.0.1::$S3_PORT" --entrypoint sh "$S3_IMAGE" -c \
  "weed server -dir=/data -ip.bind=0.0.0.0 -s3 & until echo s3.bucket.list | weed shell -master localhost:9333 2>/dev/null | grep -q $BUCKET; do echo s3.bucket.create -name $BUCKET | weed shell -master localhost:9333 >/dev/null 2>&1; sleep 1; done; wait" > /dev/null
docker network connect --alias object-store "$NET" "$RUN-s3"
docker run -d --name "$RUN-db" --network "$NET" \
  -e POSTGRES_HOST_AUTH_METHOD=trust -e POSTGRES_DB=wallet-backend "$PG_IMAGE" \
  postgres -c timescaledb.enable_chunk_skipping=on -c timescaledb.enable_sparse_index_bloom=on > /dev/null
S3_URL="http://$(docker port "$RUN-s3" "$S3_PORT" | head -1)"
wait_for "object store bucket" curl -sf "$S3_URL/$BUCKET"
wait_for "postgres" psql -c 'SELECT 1'
step "object store and postgres ready"

# 2. Lake: the entry's ledgers in the Galexie layout, one prefix per run.
LAKE="$BUCKET/$RUN/$ID"
go run ./spike/lake -endpoint "$S3_URL" -bucket-path "$LAKE" "$ENTRY" | sed 's/^/       /'
step "lake written to $LAKE"

# 3. Database: migrations of this ref, then seed the cursor so live ingestion starts at FIRST.
# On an empty database live mode ignores START_LEDGER and starts from the history archive's
# latest checkpoint instead, which is neither offline nor our range.
psql -c 'CREATE EXTENSION IF NOT EXISTS timescaledb' > /dev/null
docker run --rm --network "$NET" -e DATABASE_URL="$DB_URL" "$WB_IMAGE" migrate up > "$OUT/migrate.log" 2>&1
psql -c "INSERT INTO ingest_store (key, value) VALUES
  ('latest_ingest_ledger', '$((FIRST - 1))'), ('oldest_ingest_ledger', '$((FIRST - 1))')" > /dev/null
step "migrated, cursor seeded at $((FIRST - 1))"

# 4. Ingest. The archive and RPC URLs point at nothing: with a seeded cursor live ingestion
# does not read the archive, and the network is internal anyway. A restart policy shows
# whether a failing ledger is retried forever, as it would be in a deployment.
docker run -d --name "$RUN-ingest" --network "$NET" --restart on-failure \
  -e DATABASE_URL="$DB_URL" \
  -e LEDGER_BACKEND_TYPE=datastore \
  -e DATASTORE_BUCKET_PATH="$LAKE" \
  -e DATASTORE_ENDPOINT_URL="http://object-store:$S3_PORT" \
  -e DATASTORE_REGION=us-east-1 \
  -e DATASTORE_BUFFER_SIZE=2 -e DATASTORE_NUM_WORKERS=1 -e DATASTORE_RETRY_WAIT=1s \
  -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_REGION \
  -e NETWORK_PASSPHRASE="$PASSPHRASE" \
  -e NETWORK=ledgershapes \
  -e START_LEDGER="$FIRST" \
  -e ARCHIVE_URL=http://127.0.0.1:9/ \
  -e RPC_URL=http://127.0.0.1:9/ \
  -e STELLAR_ENVIRONMENT=development \
  -e LOG_LEVEL=INFO \
  "$WB_IMAGE" ingest > /dev/null
step "ingest started"

# 5. Wait for a verdict.
VERDICT=stuck
END=$(( $(date +%s) + DEADLINE ))
while [ "$(date +%s)" -lt "$END" ]; do
  if [ "$(cursor)" -ge "$LAST" ]; then VERDICT=reached; break; fi
  if [ "$(docker inspect -f '{{.RestartCount}}' "$RUN-ingest")" -ge 2 ]; then
    # Logs are read into a variable first: with pipefail, grep -q closing the pipe early
    # would make the pipeline fail.
    LOGS=$(docker logs "$RUN-ingest" 2>&1)
    if grep -q 'Starting ingestion from ledger' <<< "$LOGS"; then VERDICT=halted; else VERDICT=no-start; fi
    break
  fi
  sleep 1
done
step "verdict: $VERDICT  cursor $(cursor)  restarts $(docker inspect -f '{{.RestartCount}}' "$RUN-ingest")"
# The first error of the run, as the process printed it.
LOGS=$(docker logs "$RUN-ingest" 2>&1)
grep -m1 -E 'level=(error|fatal)|^panic:' <<< "$LOGS" | cut -c1-600 | sed 's/^/       /' || true

# 6. Observe: what landed in the focus ledger.
{
  echo "-- transactions in the focus ledger"
  psql -c "SELECT encode(hash, 'hex'), ledger_number FROM transactions WHERE ledger_number = $FOCUS ORDER BY to_id"
  echo "-- signer state changes in the focus ledger"
  psql -c "SELECT state_change_reason, encode(account_id, 'hex'), encode(signer_account_id, 'hex'), signer_weight_old, signer_weight_new
           FROM state_changes WHERE ledger_number = $FOCUS AND signer_account_id IS NOT NULL ORDER BY to_id"
  echo "-- participants of the focus ledger's transactions"
  psql -c "SELECT DISTINCT encode(ta.account_id, 'hex') FROM transactions_accounts ta
           JOIN transactions t ON t.to_id = ta.tx_to_id WHERE t.ledger_number = $FOCUS ORDER BY 1"
} > "$OUT/observe.txt" 2>&1 || true
sed 's/^/       /' "$OUT/observe.txt"
step "done, logs in $OUT"
