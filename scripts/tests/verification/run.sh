#!/usr/bin/env bash
# Exercise generation comparisons and verification wiring without Docker.
set -euo pipefail

root="$(cd "$(dirname "$0")/../../.." && pwd)"
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
fixture="$scratch/repo with spaces"
mkdir -p "$fixture/scripts/verification" "$fixture/.githooks" "$scratch/bin" "$scratch/tmp"
cp "$root"/scripts/verification/*.sh "$fixture/scripts/verification/"
cp "$root/.githooks/pre-commit" "$fixture/.githooks/"
mkdir -p "$fixture/backend"
printf '{"openapi":"fixture"}\n' > "$fixture/backend/spec.expected"
cp "$fixture/backend/spec.expected" "$fixture/backend/openapi.json"
for pkg in frontend admin; do
  mkdir -p "$fixture/$pkg/src/generated" "$fixture/$pkg/src/expected" "$fixture/$pkg/node_modules"
  printf '{}\n' > "$fixture/$pkg/package.json"
  printf '{}\n' > "$fixture/$pkg/tsconfig.json"
  printf 'export default {}\n' > "$fixture/$pkg/orval.config.ts"
  printf 'export type Card = string\n' > "$fixture/$pkg/src/expected/card.ts"
  cp "$fixture/$pkg/src/expected/card.ts" "$fixture/$pkg/src/generated/card.ts"
done

cat > "$scratch/bin/go" <<'GO'
#!/usr/bin/env bash
set -euo pipefail
if [ "${FAIL_GENERATOR:-}" = go ]; then exit 7; fi
[ "$1" = build ] && [ "$2" = -o ]
cat > "$3" <<'GEN'
#!/usr/bin/env bash
cp "$FIXTURE_ROOT/backend/spec.expected" openapi.json
GEN
chmod +x "$3"
GO
cat > "$scratch/bin/bun" <<'BUN'
#!/usr/bin/env bash
set -euo pipefail
if [ "${FAIL_GENERATOR:-}" = bun ]; then exit 7; fi
[ "$*" = 'run codegen' ]
mkdir -p src/generated
cp -R src/expected/. src/generated/
BUN
cat > "$scratch/bin/docker" <<'DOCKER'
#!/usr/bin/env bash
printf '%s|%s\n' "${COMPOSE_PROJECT_NAME:-worktree}" "$*" >> "$TRACE"
if [ -n "${FAIL_MATCH:-}" ] && [[ "$*" == *"$FAIL_MATCH"* ]]; then exit 7; fi
if [ "${FAIL_CHECK:-}" = 1 ] && [[ "$*" == *check-generated.sh* ]]; then exit 7; fi
if [ "${FAIL_SHARD:-}" = 1 ] && [[ "$*" == *backend-test-shard.py* ]]; then exit 7; fi
if [ "${FAIL_E2E:-}" = outer-signal ] && [[ "$*" == *' up '* && "$*" == *catalog-fixture* ]]; then
  read -r outer < "$SIGNAL_DIR/pid"
  kill -TERM "$outer"
  exit 0
fi
if [[ "$*" == *'bunx playwright test'* ]]; then
  case "${FAIL_E2E:-}" in
    fail) exit 7 ;;
    signal) kill -TERM "$PPID"; exit 143 ;;
  esac
fi
if [ "${FAIL_E2E:-}" = outer-signal ] && [[ "$*" == *' down' ]] && [ "$(grep -c ' down$' "$TRACE")" -eq 2 ]; then
  printf 'ready\n' > "$SIGNAL_DIR/cleanup-ready"
  read -r release < "$SIGNAL_DIR/cleanup-release"
  touch "$SIGNAL_DIR/cleaned"
fi
DOCKER
cat > "$scratch/bin/git" <<'GIT'
#!/usr/bin/env bash
case "$*" in
  'rev-parse --show-toplevel') printf '%s\n' "$FIXTURE_ROOT" ;;
  'diff --cached --quiet') exit 1 ;;
  'diff --cached --name-only --no-renames') printf '%s\n' "$STAGED" ;;
  *) exit 2 ;;
esac
GIT
chmod +x "$scratch/bin/"*
export PATH="$scratch/bin:$PATH" FIXTURE_ROOT="$fixture" TMPDIR="$scratch/tmp"
export TRACE="$scratch/trace" STAGED='backend/example.go'

pass() {
  "$@" > "$scratch/output" 2>&1 || { printf 'FAIL: %s\n' "$*" >&2; cat "$scratch/output" >&2; exit 1; }
}
fail() {
  if "$@" > "$scratch/output" 2>&1; then
    printf 'FAIL: expected rejection: %s\n' "$*" >&2
    exit 1
  fi
}
check="$fixture/scripts/verification/check-generated.sh"
for component in backend frontend admin; do
  pass bash "$check" "$component"
done
printf 'stale spec\n' > "$fixture/backend/openapi.json"
fail bash "$check" backend
test "$(<"$fixture/backend/openapi.json")" = 'stale spec'
cp "$fixture/backend/spec.expected" "$fixture/backend/openapi.json"
fail env FAIL_GENERATOR=go bash "$check" backend
for pkg in frontend admin; do
  printf 'stale client\n' > "$fixture/$pkg/src/generated/card.ts"
  fail bash "$check" "$pkg"
  test "$(<"$fixture/$pkg/src/generated/card.ts")" = 'stale client'
  cp "$fixture/$pkg/src/expected/card.ts" "$fixture/$pkg/src/generated/card.ts"
  printf 'unexpected\n' > "$fixture/$pkg/src/generated/extra.ts"
  fail bash "$check" "$pkg"
  test -f "$fixture/$pkg/src/generated/extra.ts"
  rm "$fixture/$pkg/src/generated/extra.ts"
  rm "$fixture/$pkg/src/generated/card.ts"
  fail bash "$check" "$pkg"
  test ! -f "$fixture/$pkg/src/generated/card.ts"
  cp "$fixture/$pkg/src/expected/card.ts" "$fixture/$pkg/src/generated/card.ts"
  fail env FAIL_GENERATOR=bun bash "$check" "$pkg"
done
fail bash "$check" unknown
test -z "$(find "$TMPDIR" -mindepth 1 -maxdepth 1 -print)"
echo 'PASS: drift, missing/extra files, generator failures and cleanup; working files unchanged'

: > "$TRACE"
pass bash "$fixture/scripts/verification/backend.sh" test
grep -F -- '--wait db backend-tools' "$TRACE" >/dev/null
grep -F -- 'go test' "$TRACE" >/dev/null
grep -F -- '-count=1' "$TRACE" >/dev/null || { echo 'FAIL: backend test results can come from cache' >&2; exit 1; }
grep -F -- '-timeout=20m' "$TRACE" >/dev/null || { echo 'FAIL: backend tests lack the 20-minute limit' >&2; exit 1; }
grep -F -- '-race' "$TRACE" >/dev/null
echo 'PASS: backend tests are uncached, race-checked and bounded at 20 minutes'

for pkg in frontend admin; do
  : > "$TRACE"
  pass bash "$fixture/scripts/verification/frontend.sh" --package "$pkg" test --shard=2/4
  grep -F -- "-w /workspace/$pkg frontend-tools bun run test --shard=2/4" "$TRACE" >/dev/null
  test "$(grep -c -- 'bun run test' "$TRACE")" -eq 1
done
echo 'PASS: frontend test arguments reach the package runner exactly once'

: > "$TRACE"
pass bash "$fixture/scripts/verification/backend.sh"
for command in 'check-generated.sh backend' 'go build ./...' 'go vet ./...' 'gofmt -l .' 'golangci-lint run' 'go test -race'; do
  grep -F -- "$command" "$TRACE" >/dev/null
done
test "$(grep -c ' up ' "$TRACE")" -eq 2
grep -F -- '--wait backend-tools' "$TRACE" >/dev/null
grep -F -- '--wait db' "$TRACE" >/dev/null
: > "$TRACE"
fail env FAIL_CHECK=1 bash "$fixture/scripts/verification/backend.sh"
fail grep -F -- 'go build' "$TRACE"
fail grep -F -- '--wait db' "$TRACE"
for pkg in frontend admin; do
  : > "$TRACE"
  pass bash "$fixture/scripts/verification/frontend.sh" --package "$pkg" codegen
  grep -F -- "check-generated.sh $pkg" "$TRACE" >/dev/null
  : > "$TRACE"
  pass bash "$fixture/scripts/verification/frontend.sh" --package "$pkg"
  grep -F -- "check-generated.sh $pkg" "$TRACE" >/dev/null
done
fail env FAIL_CHECK=1 bash "$fixture/scripts/verification/backend.sh" codegen
for pkg in frontend admin; do
  fail env FAIL_CHECK=1 bash "$fixture/scripts/verification/frontend.sh" --package "$pkg" codegen
done
echo 'PASS: full verification and explicit codegen steps enforce generated contracts'

for outcome in pass fail signal; do
  : > "$TRACE"
  if [ "$outcome" = pass ]; then
    pass env COMPOSE_PROJECT_NAME=worktree-case bash "$fixture/scripts/verification/frontend.sh" e2e e2e/catalog.spec.ts
  else
    fail env COMPOSE_PROJECT_NAME=worktree-case FAIL_E2E="$outcome" bash "$fixture/scripts/verification/frontend.sh" e2e
  fi
  grep -F -- '--wait api-ready web admin frontend-tools catalog-fixture' "$TRACE" >/dev/null
  if grep -v '^e2e-worktree-case|' "$TRACE" >/dev/null; then
    echo 'FAIL: e2e changed the ordinary worktree stack' >&2
    exit 1
  fi
  test "$(grep -c ' down$' "$TRACE")" -eq 2
  test "$(tail -n 1 "$TRACE")" = "e2e-worktree-case|compose --project-directory $fixture down"
done
echo 'PASS: e2e starts fresh and removes its isolated Admin grant on success, failure and TERM'

: > "$TRACE"
signal_dir="$scratch/signals"
mkdir -p "$signal_dir"
mkfifo "$signal_dir/pid" "$signal_dir/cleanup-ready" "$signal_dir/cleanup-release"
env COMPOSE_PROJECT_NAME=worktree-case FAIL_E2E=outer-signal SIGNAL_DIR="$signal_dir" \
  bash "$fixture/scripts/verification/frontend.sh" e2e > "$scratch/output" 2>&1 &
outer=$!
printf '%s\n' "$outer" > "$signal_dir/pid"
read -r ready < "$signal_dir/cleanup-ready"
waiting=false
if kill -0 "$outer" 2>/dev/null; then waiting=true; fi
printf 'release\n' > "$signal_dir/cleanup-release"
status=0
wait "$outer" || status=$?
if [ "$waiting" != true ] || [ "$status" -ne 143 ] || [ ! -f "$signal_dir/cleaned" ]; then
  echo "FAIL: outer TERM did not wait for e2e cleanup (waiting=$waiting, status=$status, cleaned=$(test -f "$signal_dir/cleaned" && echo yes || echo no))" >&2
  exit 1
fi
if grep -F 'bunx playwright test' "$TRACE" >/dev/null; then
  echo 'FAIL: e2e started Playwright after outer TERM' >&2
  exit 1
fi
echo 'PASS: outer TERM reaches e2e and waits for cleanup before exit 143'

for staged in backend/example.go backend/openapi.json frontend/src/example.ts admin/src/example.ts frontend/tooling.Dockerfile compose.yaml compose.defaults.env scripts/verification/lib.sh .githooks/pre-commit; do
  : > "$TRACE"
  export STAGED="$staged"
  pass bash "$fixture/.githooks/pre-commit"
  backend_checks=0
  frontend_checks=0
  admin_checks=0
  case "$staged" in
    backend/example.go) backend_checks=1 ;;
    backend/openapi.json) backend_checks=1 ;;
    frontend/tooling.Dockerfile) frontend_checks=1; admin_checks=1 ;;
    frontend/*) frontend_checks=1 ;;
    admin/*) admin_checks=1 ;;
    *) backend_checks=1; frontend_checks=1; admin_checks=1 ;;
  esac
  test "$(grep -c 'go vet' "$TRACE" || :)" -eq "$backend_checks"
  test "$(grep -c 'gofmt -l' "$TRACE" || :)" -eq "$backend_checks"
  test "$(grep -c 'golangci-lint run' "$TRACE" || :)" -eq "$backend_checks"
  for pkg in frontend admin; do
    expected=$frontend_checks
    [ "$pkg" != admin ] || expected=$admin_checks
    for command in lint check typecheck; do
      test "$(grep -cF -- "-w /workspace/$pkg frontend-tools bun run $command" "$TRACE" || :)" -eq "$expected"
    done
    if [ "$staged" = backend/openapi.json ]; then expected=1; fi
    test "$(grep -cF -- "-w /workspace/$pkg frontend-tools bun install --frozen-lockfile" "$TRACE" || :)" -eq "$expected"
    test "$(grep -cF -- "check-generated.sh $pkg" "$TRACE" || :)" -eq "$expected"
  done
  expected=$((backend_checks + frontend_checks + admin_checks))
  [ "$staged" != backend/openapi.json ] || expected=3
  test "$(grep -c ' up ' "$TRACE")" -eq "$expected"
  case "$staged" in
    backend/example.go)
      grep -F -- 'check-generated.sh backend' "$TRACE" >/dev/null
      if grep -F -- 'check-generated.sh frontend' "$TRACE" >/dev/null; then
        echo 'FAIL: backend-only changes checked the frontend client' >&2
        exit 1
      fi
      if grep -F -- 'check-generated.sh admin' "$TRACE" >/dev/null; then
        echo 'FAIL: backend-only changes checked the Admin client' >&2
        exit 1
      fi
      ;;
    backend/openapi.json)
      for component in backend frontend admin; do
        grep -F -- "check-generated.sh $component" "$TRACE" >/dev/null
      done
      ;;
    frontend/* | admin/*)
      pkg=${staged%%/*}
      grep -F -- "check-generated.sh $pkg" "$TRACE" >/dev/null
      ;;
  esac
done
fail env FAIL_CHECK=1 bash "$fixture/.githooks/pre-commit"
echo 'PASS: hook selectors preserve every check with one setup/install per selected package'

# The hook must collect check failures, but must not use failed setup.
export STAGED=scripts/verification/lib.sh
for command in 'gofmt -l' 'go vet' 'golangci-lint run' 'check-generated.sh backend' 'bun run lint' 'bun run check' 'bun run typecheck' 'check-generated.sh frontend'; do
  : > "$TRACE"
  fail env FAIL_MATCH="$command" bash "$fixture/.githooks/pre-commit"
  for last in 'check-generated.sh backend' 'check-generated.sh frontend' 'check-generated.sh admin'; do
    grep -F -- "$last" "$TRACE" >/dev/null
  done
  for check in 'gofmt -l' 'go vet' 'golangci-lint run'; do
    test "$(grep -cF -- "$check" "$TRACE")" -eq 1
  done
  for check in 'bun run lint' 'bun run check' 'bun run typecheck'; do
    test "$(grep -cF -- "$check" "$TRACE")" -eq 2
  done
done
for command in '--wait backend-tools' '--wait frontend-tools' 'bun install --frozen-lockfile'; do
  : > "$TRACE"
  fail env FAIL_MATCH="$command" bash "$fixture/.githooks/pre-commit"
  if [ "$command" = '--wait backend-tools' ]; then
    fail grep -F -- 'backend-tools go vet' "$TRACE"
    fail grep -F -- 'check-generated.sh backend' "$TRACE"
    grep -F -- 'check-generated.sh admin' "$TRACE" >/dev/null
  else
    fail grep -F -- 'bun run lint' "$TRACE"
    fail grep -F -- 'check-generated.sh frontend' "$TRACE"
    fail grep -F -- 'check-generated.sh admin' "$TRACE"
    grep -F -- 'check-generated.sh backend' "$TRACE" >/dev/null
    test "$(grep -c -- '--wait frontend-tools' "$TRACE")" -eq 2
  fi
done
for command in '--wait backend-tools' '--wait db'; do
  : > "$TRACE"
  fail env FAIL_MATCH="$command" bash "$fixture/scripts/verification/backend.sh"
  fail grep -F -- 'go test' "$TRACE"
done
for command in '--wait frontend-tools' 'bun install --frozen-lockfile' 'bun run lint'; do
  : > "$TRACE"
  fail env FAIL_MATCH="$command" bash "$fixture/scripts/verification/frontend.sh" --package admin
  fail grep -F -- 'bun run check' "$TRACE"
done
echo 'PASS: hook collects check failures; setup failures block dependent checks; full gates stop early'

: > "$TRACE"
pass bash "$fixture/scripts/verification/backend.sh" test-shard 2 4
grep -F -- '--wait db backend-tools' "$TRACE" >/dev/null
grep -F -- 'python3 /workspace/scripts/verification/backend-test-shard.py 2 4' "$TRACE" >/dev/null
fail env FAIL_SHARD=1 bash "$fixture/scripts/verification/backend.sh" test-shard 2 4
echo 'PASS: backend shard arguments and failures reach the verification caller'
