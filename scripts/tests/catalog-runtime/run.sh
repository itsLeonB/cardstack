#!/usr/bin/env bash
# Local-only proof with the worker seccomp profile; never uses live providers.
set -euo pipefail
cd "$(dirname "$0")/../../.."
IMAGE=${1:?usage: run.sh WORKER_IMAGE catalog09_unique_name API_IMAGE}
NAME=${2:?use a fresh catalog09_ name; resources remain for parent cleanup}
MIGRATE_IMAGE=${3:?pass the API/migration image built from the same source}
[[ "$NAME" =~ ^catalog09_[a-z0-9_]+$ ]] || exit 2
IMAGE=$(docker image inspect "$IMAGE" --format '{{.Id}}')
MIGRATE_IMAGE=$(docker image inspect "$MIGRATE_IMAGE" --format '{{.Id}}')
NETWORK=$NAME
VOLUME=$NAME
TOKEN="fixture-runtime-$NAME"
docker run --rm --network none --entrypoint sh "$MIGRATE_IMAGE" -ec 'test -x /api; test -x /migrate; test ! -e /catalog-worker; ! command -v chromium'
docker run --rm --network none --entrypoint sh "$IMAGE" -ec 'test -x /catalog-worker; test ! -e /api; test ! -e /migrate'
DB_CONTAINER=$(docker compose ps -q db)
test -n "$DB_CONTAINER"
echo "catalog runtime worker=$IMAGE migrate=$MIGRATE_IMAGE resources=$NAME db=$DB_CONTAINER"
containers=()
finish() {
  for c in "${containers[@]}"; do
    docker update --restart no "$c" >/dev/null
    docker stop --timeout 30 "$c" >/dev/null
    docker inspect "$c" --format 'retained {{.Name}} status={{.State.Status}} exit={{.State.ExitCode}} restart={{.HostConfig.RestartPolicy.Name}}'
  done
}
trap finish EXIT
sql() { docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U cardstack -d "$NAME" "$@"; }
if docker network inspect "$NETWORK" >/dev/null 2>&1 || docker volume inspect "$VOLUME" >/dev/null 2>&1; then
  echo "FAIL: use fresh resources; network or profile volume already exists" >&2
  exit 1
fi
test "$(docker compose exec -T db psql -X -U cardstack -d postgres -tAc "SELECT count(*) FROM pg_database WHERE datname='$NAME'")" = 0
test "$(docker compose exec -T db psql -X -U cardstack -d postgres -tAc "SELECT count(*) FROM pg_roles WHERE rolname='$NAME'")" = 0
docker network create --internal --label task=catalog09 "$NETWORK"
docker network connect --alias catalog09-db "$NETWORK" "$DB_CONTAINER"
docker volume create --label task=catalog09 "$VOLUME"
docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U cardstack -d postgres -c "CREATE ROLE $NAME LOGIN PASSWORD 'fixture'" -c "CREATE DATABASE $NAME OWNER $NAME"
sql -c 'CREATE EXTENSION vector'
DB_ARGS=(-e APP_ENV=debug -e DB_HOST=catalog09-db -e DB_PORT=5432 -e DB_USER="$NAME" -e DB_PASSWORD=fixture -e DB_NAME="$NAME" -e PGSSLMODE=disable)
docker run --rm --network "$NETWORK" --entrypoint /migrate "${DB_ARGS[@]}" "$MIGRATE_IMAGE"
# Instrument only this private fixture role; cluster settings and other roles stay unchanged.
docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U cardstack -d postgres -c "ALTER ROLE $NAME SET log_statement = 'all'"
docker run --rm --network none --mount "type=volume,src=$VOLUME,dst=/home/nonroot/.cache/cardstack" --entrypoint sh "$IMAGE" -ec 'test "$(id -u):$(id -g)" = 65532:1000; test "$(stat -c "%u:%g %a" /home/nonroot/.cache/cardstack)" = "65532:65532 700"; printf catalog09-retained > /home/nonroot/.cache/cardstack/catalog09-marker'
launch() {
  local c=$1
  docker run -d --name "$c" --label task=catalog09 --network "$NETWORK" --shm-size=256m --security-opt "seccomp=$PWD/backend/infra/catalog-worker/seccomp.json" --restart always --mount "type=volume,src=$VOLUME,dst=/home/nonroot/.cache/cardstack" "${DB_ARGS[@]}" -e APP_PORT=8080 -e "CATALOG_WORKER_TOKEN=$TOKEN" -e R2_ACCOUNT_ID=fixture -e R2_ACCESS_KEY_ID=fixture -e R2_SECRET_ACCESS_KEY=fixture -e R2_BUCKET=fixture -e GEMINI_API_KEY=fixture -e EMBEDDING_MODEL=fixture-model -e IMAGE_BASE_URL=https://fixture.invalid "$IMAGE"
  containers+=("$c")
  docker inspect "$c" --format 'image={{.Image}} hostname={{.Config.Hostname}} user={{.Config.User}} entrypoint={{json .Config.Entrypoint}} security={{json .HostConfig.SecurityOpt}} apparmor={{.AppArmorProfile}} privileged={{.HostConfig.Privileged}} capadd={{json .HostConfig.CapAdd}}'
}
request() {
  local c=$1 path=$2
  shift 2
  local ip
  ip=$(docker inspect "$c" --format "{{(index .NetworkSettings.Networks \"$NETWORK\").IPAddress}}")
  curl --noproxy '*' --silent --show-error --connect-timeout 2 --max-time 5 --output /dev/null --write-out '%{http_code}' "$@" "http://$ip:8080$path"
}
ready() {
  local c=$1 ok=false
  for ((i=0;i<45;i++)); do
    if test "$(request "$c" /health 2>/dev/null || true)" = 200; then ok=true; break; fi
    sleep 1
  done
  if test "$ok" != true; then
    echo "FAIL: $c real browser/HTTP readiness" >&2
    return 1
  fi
  docker exec "$c" sh -ec '
    test "$(cat /home/nonroot/.cache/cardstack/catalog09-marker)" = catalog09-retained
    test "$(id -u):$(id -g)" = 65532:1000
    test "$(stat -c "%u:%g %a" /home/nonroot/.cache/cardstack)" = "65532:65532 700"
    test -w /home/nonroot/.cache/cardstack
    test -u /usr/lib/chromium/chrome-sandbox
    vips black /tmp/catalog09.v 256 512 --bands 3
    vips thumbnail /tmp/catalog09.v /tmp/catalog09.webp[Q=90] 128 --height 128 --size down
    test "$(vipsheader -f width /tmp/catalog09.webp)" = 64
    test "$(vipsheader -f height /tmp/catalog09.webp)" = 128
    container_filters=$(grep "^Seccomp_filters:" /proc/1/status | tr -cd "0-9")
    if test -z "$container_filters"; then
      echo "UNVERIFIED: kernel does not expose Seccomp_filters" >&2
      exit 1
    fi
    renderers=0
    for p in /proc/[0-9]*; do
      test -r "$p/comm" || continue
      test "$(cat "$p/comm")" = chromium || continue
      cmd=$(tr "\000" " " < "$p/cmdline")
      case "$cmd" in *--no-sandbox*|*--disable-setuid-sandbox*|*--disable-namespace-sandbox*|*--disable-seccomp-filter-sandbox*) exit 1;; esac
      case "$cmd" in *--type=renderer*)
        grep -Eq "^Seccomp:[[:space:]]+2$" "$p/status"
        renderer_filters=$(grep "^Seccomp_filters:" "$p/status" | tr -cd "0-9")
        if test -z "$renderer_filters"; then
          echo "UNVERIFIED: renderer does not expose Seccomp_filters" >&2
          exit 1
        fi
        test "$renderer_filters" -gt "$container_filters"
        grep -Eq "^NoNewPrivs:[[:space:]]+1$" "$p/status"
        test "$(readlink "$p/ns/pid")" != "$(readlink /proc/1/ns/pid)"
        renderers=$((renderers+1));;
      esac
    done
    test "$renderers" -gt 0
  '
  echo "PASS: $c HTTP ready; marker/ownership/vips/sandbox renderer extra seccomp filter/NoNewPrivs1/separate PID namespace"
}
signal_worker() {
  local status=0
  docker exec "$1" sh -ec 'for p in /proc/[0-9]*; do test -r "$p/comm" || continue; test "$(cat "$p/comm")" = catalog-worker || continue; kill -"$1" "${p##*/}"; exit; done; exit 1' sh "$2" || status=$?
  test "$status" = 0 -o "$status" = 137
}
launch "${NAME}_direct"
ready "${NAME}_direct"
test "$(sql -tAc 'SELECT count(*) FROM catalog_runs')" = 0
test "$(sql -tAc "SELECT count(*) FROM information_schema.schemata WHERE schema_name='catalog_dbos'")" = 0
path=/internal/catalog-runs/00000000-0000-0000-0000-000000000001/start
test "$(request "${NAME}_direct" "$path" -X POST)" = 401
test "$(request "${NAME}_direct" "$path" -X POST -H 'Authorization: Bearer wrong-fixture-token')" = 401
test "$(request "${NAME}_direct" /internal/catalog-runs/not-a-uuid/start -X POST -H "Authorization: Bearer $TOKEN")" = 400
# Calibrate the fixture role's SQL logging before the quiet window. Do not use aggregate
# database transaction counts: maintenance and delayed stats can change those without worker SQL.
canary_start=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)
docker compose exec -T -e PGPASSWORD=fixture db psql -X -v ON_ERROR_STOP=1 -h localhost -U "$NAME" -d "$NAME" -qtAc "SELECT 'runtime-canary-$NAME'" >/dev/null
docker logs --since "$canary_start" "$DB_CONTAINER" 2>&1 | grep -F "runtime-canary-$NAME" >/dev/null
idle_start=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)
for ((i=0;i<70;i++)); do
  test "$(request "${NAME}_direct" /health)" = 200
  sleep 1
done
idle_end=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)
statements=$(docker logs --since "$idle_start" --until "$idle_end" "$DB_CONTAINER" 2>&1 | grep -Ec 'LOG:[[:space:]]+(statement:|execute )|STATEMENT:' || true)
printf 'idle SQL log entries=%s\n' "$statements"
test "$statements" = 0
echo 'PASS: 70 seconds HTTP-ready idle with calibrated fixture-role SQL logging; zero statement entries; no worker polling'
# Start directly at collection with no provider jobs: exercises real HTTP/SQL without any external call.
id=$(sql -qtAc "INSERT INTO catalog_runs (state, step, dispatch_id) VALUES ('pending', 'collect-embeddings', uuidv7()) RETURNING id")
dispatch=$(sql -qtAc "SELECT dispatch_id FROM catalog_runs WHERE id='$id'")
test "$(request "${NAME}_direct" "/internal/catalog-runs/$id/start" -X POST -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $dispatch")" = 202
for ((i=0;i<20;i++)); do
  if test "$(sql -tAc "SELECT state FROM catalog_runs WHERE id='$id'")" = success; then break; fi
  sleep 1
done
test "$(sql -tAc "SELECT state || ':' || step FROM catalog_runs WHERE id='$id'")" = success:collect-embeddings
test "$(sql -tAc 'SELECT count(*) FROM catalog_runs')" = 1
test "$(request "${NAME}_direct" "/internal/catalog-runs/$id/start" -X POST -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $dispatch")" = 409
echo 'PASS: authenticated real-container request after idle -> same-row collection checkpoint -> success; terminal duplicate rejected; empty provider-job input'
first_host=$(docker inspect "${NAME}_direct" --format '{{.Config.Hostname}}')
docker update --restart no "${NAME}_direct" >/dev/null
signal_worker "${NAME}_direct" TERM
test "$(docker wait "${NAME}_direct")" = 0
echo 'PASS: direct Go SIGTERM -> actual container exit0'
launch "${NAME}_normal"
test "$(docker inspect "${NAME}_normal" --format '{{.Config.Hostname}}')" != "$first_host"
ready "${NAME}_normal"
docker update --restart no "${NAME}_normal" >/dev/null
docker stop --timeout 30 "${NAME}_normal"
normal_exit=$(docker inspect "${NAME}_normal" --format '{{.State.ExitCode}}')
test "$normal_exit" = 0 -o "$normal_exit" = 143
echo "normal docker stop exit=$normal_exit"
launch "${NAME}_crash"
test "$(docker inspect "${NAME}_crash" --format '{{.Config.Hostname}}')" != "$(docker inspect "${NAME}_normal" --format '{{.Config.Hostname}}')"
ready "${NAME}_crash"
# A saved but undelivered run is legitimate input, not proof that earlier steps executed.
pending=$(sql -qtAc "INSERT INTO catalog_runs (state, step, dispatch_id) VALUES ('pending', 'collect-embeddings', uuidv7()) RETURNING id")
pending_dispatch=$(sql -qtAc "SELECT dispatch_id FROM catalog_runs WHERE id='$pending'")
before=$(docker inspect "${NAME}_crash" --format '{{.State.Pid}} {{.State.StartedAt}}')
start=$(date -u +%Y-%m-%dT%H:%M:%SZ)
signal_worker "${NAME}_crash" KILL
for ((i=0;i<45;i++)); do
  if test "$(docker inspect "${NAME}_crash" --format '{{.RestartCount}}')" = 1; then break; fi
  sleep 1
done
test "$(docker inspect "${NAME}_crash" --format '{{.RestartCount}}')" = 1
ready "${NAME}_crash"
test "$(docker inspect "${NAME}_crash" --format '{{.State.Pid}} {{.State.StartedAt}}')" != "$before"
test "$(sql -tAc "SELECT state || ':' || step FROM catalog_runs WHERE id='$pending'")" = pending:collect-embeddings
test "$(sql -qtAc "SELECT dispatch_id FROM catalog_runs WHERE id='$pending'")" = "$pending_dispatch"
test "$(request "${NAME}_crash" "/internal/catalog-runs/$pending/start" -X POST -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $pending_dispatch")" = 202
for ((i=0;i<20;i++)); do
  if test "$(sql -tAc "SELECT state FROM catalog_runs WHERE id='$pending'")" = success; then break; fi
  sleep 1
done
test "$(sql -tAc "SELECT state FROM catalog_runs WHERE id='$pending'")" = success
events=$(docker events --since "$start" --until "$(date -u +%Y-%m-%dT%H:%M:%SZ)" --filter "container=${NAME}_crash" --filter event=die --format '{{json .Actor.Attributes}}')
printf '%s\n' "$events"
grep -q '"exitCode":"137"' <<< "$events"
grep -q '"restarting":"true"' <<< "$events"
echo "PASS: split images, authenticated HTTP, idle silence, manual saved-step start, clean stop, new-hostname profile reuse, SIGKILL -> daemon restart without command auto-resume; worker=$IMAGE migrate=$MIGRATE_IMAGE resources=$NAME db=$DB_CONTAINER"
