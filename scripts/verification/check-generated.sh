#!/usr/bin/env bash
# Generate in a temporary mirror so checks never rewrite the working tree.
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
component=${1:?usage: check-generated.sh backend|frontend|admin}
case "$component" in
  backend | frontend | admin) ;;
  *) echo "usage: $0 backend|frontend|admin" >&2; exit 2 ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

if [ "$component" = backend ]; then
  (cd "$root/backend" && go build -o "$tmp/genspec" ./cmd/genspec)
  (cd "$tmp" && ./genspec)
  if ! diff -u "$root/backend/openapi.json" "$tmp/openapi.json"; then
    echo "OpenAPI is stale. Run: docker compose exec backend-tools go run ./cmd/genspec" >&2
    exit 1
  fi
else
  mkdir -p "$tmp/backend" "$tmp/$component"
  cp "$root/backend/openapi.json" "$tmp/backend/"
  cp "$root/$component/package.json" "$root/$component/orval.config.ts" "$root/$component/tsconfig.json" "$tmp/$component/"
  cp -R "$root/$component/src" "$tmp/$component/src"
  rm -rf "$tmp/$component/src/generated"
  ln -s "$root/$component/node_modules" "$tmp/$component/node_modules"
  (cd "$tmp/$component" && bun run codegen)
  if ! diff -ru "$root/$component/src/generated" "$tmp/$component/src/generated"; then
    echo "Generated client is stale. Run: docker compose exec -w /workspace/$component frontend-tools bun run codegen" >&2
    exit 1
  fi
fi

echo "$component generated files are current"
