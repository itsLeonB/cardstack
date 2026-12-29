#!/usr/bin/env bash
# Execute the action's scope step with and without layer-cache writes.
set -euo pipefail
cd "$(dirname "$0")"
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
awk '
  /^    - name: Give each image its own layer cache scope$/ { scope = 1; next }
  scope && /^      run: \|$/ { run = 1; next }
  run && /^      env:/ { exit }
  run { sub(/^        /, ""); print }
' action.yml > "$scratch/scopes.sh"
test -s "$scratch/scopes.sh"
for target in browser lean; do
  for write in true false; do
    output="$scratch/$target-$write"
    INPUT_SERVICES=api,frontend-tools FRONTEND_TOOLS_TARGET="$target" \
      CACHE_WRITE="$write" GITHUB_OUTPUT="$output" bash -euo pipefail "$scratch/scopes.sh"
    for service in api frontend-tools; do
      scope="cardstack-$service"
      if [ "$service" = frontend-tools ]; then scope="$scope-$target"; fi
      grep -Fx "$service.cache-from=type=gha,scope=$scope" "$output" >/dev/null
      if [ "$write" = true ]; then
        grep -Fx "$service.cache-to=type=gha,mode=max,scope=$scope" "$output" >/dev/null
      fi
    done
    if [ "$write" = false ] && grep -q 'cache-to=' "$output"; then
      echo 'FAIL: read-only job exports a layer cache' >&2
      exit 1
    fi
  done
done
echo 'PASS: browser and lean images keep cache reads; only writers export layers'
