#!/usr/bin/env bash
# Exercise bootstrap env handling and startup without Docker or real env files.
set -euo pipefail

root="$(cd "$(dirname "$0")/../../.." && pwd)"
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export FIXTURE_ROOT="$scratch/worktree with spaces" MAIN_ROOT="$scratch/main checkout"
mkdir -p "$FIXTURE_ROOT/scripts/verification" "$MAIN_ROOT" "$scratch/bin"
cp "$root/scripts/bootstrap-worktree.sh" "$FIXTURE_ROOT/scripts/"
cp "$root"/scripts/verification/{lib,frontend}.sh "$FIXTURE_ROOT/scripts/verification/"
for dir in backend frontend admin; do
  mkdir -p "$FIXTURE_ROOT/$dir" "$MAIN_ROOT/$dir"
done
for file in .envrc backend/.env frontend/.env admin/.env; do
  printf 'fixture-private-value\n' > "$MAIN_ROOT/$file"
done
printf 'keep-existing\n' > "$FIXTURE_ROOT/backend/.env"

cat > "$scratch/bin/git" <<'GIT'
#!/usr/bin/env bash
case "$*" in
  'rev-parse --show-toplevel') printf '%s\n' "$FIXTURE_ROOT" ;;
  'worktree list --porcelain') printf 'worktree %s\n\nworktree %s\n' "$MAIN_ROOT" "$FIXTURE_ROOT" ;;
  *) exit 2 ;;
esac
GIT
cat > "$scratch/bin/docker" <<'DOCKER'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$TRACE"
case "$*" in
  *' up '*)
    if [ "${FAIL_START:-}" = 1 ]; then echo 'fixture startup failed' >&2; exit 7; fi
    ;;
  *'bun install --frozen-lockfile'*)
    if [ "${FAIL_INSTALL:-}" = 1 ]; then echo 'fixture install failed' >&2; exit 8; fi
    ;;
esac
DOCKER
cat > "$scratch/bin/direnv" <<'DIRENV'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$DIRENV_TRACE"
DIRENV
chmod +x "$scratch/bin/"*
export PATH="$scratch/bin:$PATH" TRACE="$scratch/trace" DIRENV_TRACE="$scratch/direnv-trace"
bootstrap="$FIXTURE_ROOT/scripts/bootstrap-worktree.sh"

bash "$bootstrap" > "$scratch/output" 2>&1
for file in .envrc frontend/.env admin/.env; do
  cmp "$MAIN_ROOT/$file" "$FIXTURE_ROOT/$file"
done
test "$(<"$FIXTURE_ROOT/backend/.env")" = keep-existing
grep -Fx "allow $FIXTURE_ROOT" "$DIRENV_TRACE" >/dev/null
for pkg in frontend admin; do
  grep -F -- "-w /workspace/$pkg frontend-tools bun install --frozen-lockfile" "$TRACE" >/dev/null
done
if grep -E '(^| )db( |$)' "$TRACE" >/dev/null; then
  echo 'FAIL: bootstrap starts the database' >&2
  exit 1
fi
grep -F -- '--wait backend-tools frontend-tools' "$TRACE" >/dev/null
if grep -F 'fixture-private-value' "$scratch/output" >/dev/null; then
  echo 'FAIL: bootstrap prints env values' >&2
  exit 1
fi
echo 'PASS: bootstrap copies env, keeps existing files, allows direnv and installs both packages without DB startup'

rm "$FIXTURE_ROOT/frontend/.env" "$MAIN_ROOT/frontend/.env"
rm -r "$FIXTURE_ROOT/admin"
bash "$bootstrap" > "$scratch/output" 2>&1
grep -Fx 'skipped frontend/.env (not in the main checkout)' "$scratch/output" >/dev/null
grep -Fx 'skipped admin/.env (no admin/ in this worktree)' "$scratch/output" >/dev/null
test ! -e "$FIXTURE_ROOT/frontend/.env"
test ! -e "$FIXTURE_ROOT/admin"
echo 'PASS: bootstrap skips missing source env files and absent component directories'

for failure in START INSTALL; do
  : > "$TRACE"
  status=0
  env "FAIL_$failure=1" bash "$bootstrap" > "$scratch/output" 2>&1 || status=$?
  if [ "$failure" = START ]; then
    test "$status" -eq 7
    grep -Fx 'fixture startup failed' "$scratch/output" >/dev/null
    if grep -F 'bun install' "$TRACE" >/dev/null; then
      echo 'FAIL: bootstrap installs after startup fails' >&2
      exit 1
    fi
  else
    test "$status" -eq 8
    grep -Fx 'fixture install failed' "$scratch/output" >/dev/null
  fi
done
echo 'PASS: startup and install failures retain their status and error output'

: > "$TRACE"
env FIXTURE_ROOT="$MAIN_ROOT" bash "$bootstrap" > "$scratch/output" 2>&1
test ! -s "$TRACE"
grep -F 'already in the main checkout, nothing to prepare' "$scratch/output" >/dev/null
echo 'PASS: main checkout remains a no-op'
