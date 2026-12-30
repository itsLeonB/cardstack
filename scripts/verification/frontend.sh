#!/usr/bin/env bash
# Verifies the frontend components, the user app (frontend/) and the Admin app
# (admin/), in the compose stack's tooling container.
# Usage: frontend.sh [--package frontend|admin] [install|codegen|lint|format|typecheck|test|build|e2e|pre-commit] [runner arguments]
# With no step it runs every step in order and stops at the first failure; with
# no package, both. Every step but e2e needs no API, so it starts only the
# tooling container and runs against the bind-mounted source, with no rebuild.
# e2e seeds the database, rebuilds both apps and runs the Playwright suite
# against them (docs/agents/testing.md).
set -euo pipefail

source "$(dirname "$0")/lib.sh"

run() { run_in frontend-tools "$@"; }

packages=(frontend admin)
if [ "${1:-}" = --package ]; then
  packages=("${2:?--package needs frontend or admin}")
  shift 2
fi

install() {
  up frontend-tools || return $?
  RUN_DIR=$pkg run bun install --frozen-lockfile
}

step_codegen() { RUN_DIR=$pkg run bash /workspace/scripts/verification/check-generated.sh "$pkg"; }
step_lint() { RUN_DIR=$pkg run bun run lint; }
step_format() { RUN_DIR=$pkg run bun run check; }
step_typecheck() { RUN_DIR=$pkg run bun run typecheck; }
step_test() { RUN_DIR=$pkg serialized run bun run test "$@"; }
step_build() {
  RUN_DIR=$pkg RUN_ENV="VITE_API_BASE_URL VITE_CLERK_PUBLISHABLE_KEY" \
    run bun run build
}

step_e2e() {
  export COMPOSE_PROJECT_NAME="e2e-$(printf '%s' "${COMPOSE_PROJECT_NAME:-$(basename "$root")}" | tr '[:upper:]' '[:lower:]' | tr -cd 'a-z0-9_-')"
  # The user app's key, so the built app and the suite agree on the Clerk
  # instance. CI sets it; a local run reads it from the app's env file.
  if [ -z "${VITE_CLERK_PUBLISHABLE_KEY:-}" ] && [ -f "$root/frontend/.env" ]; then
    VITE_CLERK_PUBLISHABLE_KEY="$(sed -n 's/^VITE_CLERK_PUBLISHABLE_KEY=//p' "$root/frontend/.env" | tr -d '"\r')"
    export VITE_CLERK_PUBLISHABLE_KEY
  fi
  # The API's Clerk issuer, resolved the way compose resolves it: an explicit
  # export wins, then backend/.env, then the compose.defaults.env placeholder.
  # Playwright's placeholder guard needs the same value the API sees.
  if [ -z "${CLERK_ISSUER:-}" ] && [ -f "$root/backend/.env" ]; then
    CLERK_ISSUER="$(sed -n 's/^CLERK_ISSUER=//p' "$root/backend/.env" | tr -d '"\r' | head -1)"
  fi
  if [ -z "${CLERK_ISSUER:-}" ] && [ -f "$root/compose.defaults.env" ]; then
    CLERK_ISSUER="$(sed -n 's/^CLERK_ISSUER=//p' "$root/compose.defaults.env" | tr -d '"\r' | head -1)"
  fi
  export CLERK_ISSUER
  # Only the e2e API grants Admin access to the Clerk test account.
  if [ -z "${E2E_CLERK_USER_EMAIL:-}" ] && [ -f "$root/frontend/.env" ]; then
    E2E_CLERK_USER_EMAIL="$(sed -n 's/^E2E_CLERK_USER_EMAIL=//p' "$root/frontend/.env" | tr -d '"\r')"
    export E2E_CLERK_USER_EMAIL
  fi
  export COMPOSE_FILE="$root/compose.yaml:$root/compose.e2e.yaml"
  trap 'status=$?; compose down || exit $?; exit "$status"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  # A fresh, isolated stack limits the Admin grant and recompiles the fixture.
  compose down
  up api-ready web admin frontend-tools catalog-fixture
  pkg=frontend install
  compose run --rm seed
  RUN_DIR=frontend \
    RUN_ENV="VITE_CLERK_PUBLISHABLE_KEY CLERK_SECRET_KEY CLERK_ISSUER E2E_CLERK_USER_EMAIL E2E_CLERK_USER_PASSWORD E2E_REQUIRE_SIGN_IN CI" \
    run env PLAYWRIGHT_BASE_URL=http://web:3000 PLAYWRIGHT_ADMIN_BASE_URL=http://admin:3001 \
      bunx playwright test "${@:2}"
}

steps=(codegen lint format typecheck test build)
step=${1:-all}
case "$step" in
  all | e2e | install | codegen | lint | format | typecheck | test | build | pre-commit) ;;
  *)
    echo "usage: $0 [--package frontend|admin] [${steps[*]// /|}|e2e|pre-commit]" >&2
    exit 2
    ;;
esac

if [ "$step" = e2e ] && [ "${packages[*]}" = admin ]; then
  echo "e2e runs the user app's suite: use --package frontend or no package" >&2
  exit 2
fi

failed=0
for pkg in "${packages[@]}"; do
  # admin/ is absent in worktrees cut before the Admin app existed.
  [ -d "$root/$pkg" ] || continue
  [ "$step" = e2e ] && continue
  if [ "$step" = pre-commit ]; then
    # A failed setup must not run checks with stale dependencies.
    if ! install; then
      echo "pre-commit: FAILED: $pkg setup" >&2
      failed=1
      continue
    fi
    for s in lint format typecheck codegen; do
      "step_$s" || { echo "pre-commit: FAILED: $pkg $s" >&2; failed=1; }
    done
    continue
  fi
  install
  if [ "$step" = install ]; then
    continue
  elif [ "$step" = all ]; then
    for s in "${steps[@]}"; do "step_$s"; done
  else
    "step_$step" "${@:2}"
  fi
done

if [ "$step" = e2e ] || { [ "$step" = all ] && [[ " ${packages[*]} " == *" frontend "* ]]; }; then
  (step_e2e "$@") &
  e2e_pid=$!
  # Forward cancellation, then let the isolated stack finish its cleanup.
  trap 'kill -TERM "$e2e_pid" 2>/dev/null || true; wait "$e2e_pid" || true; exit 143' TERM
  wait "$e2e_pid"
fi
exit "$failed"
