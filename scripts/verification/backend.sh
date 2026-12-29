#!/usr/bin/env bash
# Verifies the backend component in the compose stack's tooling container.
# Usage: backend.sh [codegen|build|vet|format|lint|test|test-shard INDEX TOTAL|pre-commit]
# With no argument it runs every step in order and stops at the first failure.
# A step that needs no database starts only the tooling container.
set -euo pipefail

source "$(dirname "$0")/lib.sh"

run() { run_in backend-tools "$@"; }

step_codegen() { run bash /workspace/scripts/verification/check-generated.sh backend; }
step_build() { run go build ./...; }
step_vet() { run go vet ./...; }
step_format() {
  run sh -c 'out=$(gofmt -l .); [ -z "$out" ] || { echo "gofmt: $out"; exit 1; }'
}
step_lint() { run golangci-lint run ./... --timeout=5m; }
step_test() { run go test -race -count=1 -timeout=20m ./...; }

steps=(codegen build vet format lint test)
case "${1:-all}" in
  all)
    up backend-tools
    for s in "${steps[@]}"; do
      [ "$s" != test ] || up db
      "step_$s"
    done
    ;;
  pre-commit)
    up backend-tools
    failed=0
    for s in format vet lint codegen; do
      "step_$s" || { echo "pre-commit: FAILED: backend $s" >&2; failed=1; }
    done
    exit "$failed"
    ;;
  test) up db backend-tools; step_test ;;
  codegen | build | vet | format | lint) up backend-tools; "step_$1" ;;
  test-shard)
    shift
    up db backend-tools
    run python3 /workspace/scripts/verification/backend-test-shard.py "$@"
    ;;
  *)
    echo "usage: $0 [${steps[*]// /|}|test-shard INDEX TOTAL|pre-commit]" >&2
    exit 2
    ;;
esac
