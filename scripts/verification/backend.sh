#!/usr/bin/env bash
# Verifies the backend component in the compose stack's tooling container.
# Usage: backend.sh [codegen|build|vet|format|lint|test|test-shard INDEX TOTAL]
# With no argument it runs every step in order and stops at the first failure.
# A step that needs no database starts only the tooling container.
set -euo pipefail

source "$(dirname "$0")/lib.sh"

run() { run_in backend-tools "$@"; }

step_codegen() { up backend-tools; run bash /workspace/scripts/verification/check-generated.sh backend; }
step_build() { up backend-tools; run go build ./...; }
step_vet() { up backend-tools; run go vet ./...; }
step_format() {
  up backend-tools
  run sh -c 'out=$(gofmt -l .); [ -z "$out" ] || { echo "gofmt: $out"; exit 1; }'
}
step_lint() { up backend-tools; run golangci-lint run ./... --timeout=5m; }
step_test() { up db backend-tools; run go test -race -count=1 -timeout=20m ./...; }

steps=(codegen build vet format lint test)
case "${1:-all}" in
  all) for s in "${steps[@]}"; do "step_$s"; done ;;
  codegen | build | vet | format | lint | test) "step_$1" ;;
  test-shard)
    shift
    up db backend-tools
    run python3 /workspace/scripts/verification/backend-test-shard.py "$@"
    ;;
  *)
    echo "usage: $0 [${steps[*]// /|}|test-shard INDEX TOTAL]" >&2
    exit 2
    ;;
esac
