#!/usr/bin/env python3
"""Check shard coverage and failures against a small real Go module."""

import collections
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile


root = Path(__file__).resolve().parents[3]
helper = root / "scripts/verification/backend-test-shard.py"
real_go = shutil.which("go")
assert real_go, "run in backend-tools or with Go on PATH"

with tempfile.TemporaryDirectory(prefix="backend shards ") as directory:
    fixture = Path(directory)
    (fixture / "go.mod").write_text("module fixture\n\ngo 1.23\n")
    routes = fixture / "internal/adapters/http/routes"
    routes.mkdir(parents=True)
    (routes / "routes_test.go").write_text('''package routes
import ("fmt"; "os"; "testing")
func TestMain(m *testing.M) { fmt.Println("MAIN"); os.Exit(m.Run()) }
func TestAlpha(t *testing.T) { t.Run("child", func(t *testing.T) {}) }
func TestAlphaExtra(t *testing.T) {}
func TestBravo(t *testing.T) { if os.Getenv("FAIL_ROUTE") != "" { t.Fatal("route failure") } }
func TestCharlie(t *testing.T) {}
func TestDelta(t *testing.T) {}
func TestZulu(t *testing.T) { if os.Getenv("FAIL_ROUTE") != "" { t.Fatal("route failure") } }
func FuzzAlpha(f *testing.F) {
    f.Add("seed one"); f.Add("seed two")
    f.Fuzz(func(t *testing.T, s string) {})
}
func Example() { fmt.Println("example"); // Output: example
}
''')
    other = fixture / "other"
    other.mkdir()
    (other / "other_test.go").write_text('''package other
import ("os"; "testing")
func TestOther(t *testing.T) { if os.Getenv("FAIL_OTHER") != "" { t.Fatal("other failure") } }
''')
    checks = fixture / "checks"
    checks.mkdir()
    (checks / "checks.go").write_text("package checks\nconst Value = 1\n")
    binary = fixture / "bin"
    binary.mkdir()
    go = binary / "go"
    go.write_text('''#!/usr/bin/env bash
set -euo pipefail
if [ "${FAIL_LIST:-}" = 1 ] && [ "$1" = list ]; then exit 7; fi
if [[ " $* " == *' -list '* ]]; then
  if [ "${FAIL_DISCOVERY:-}" = 1 ]; then exit 8; fi
  if [ "${EMPTY_DISCOVERY:-}" = 1 ]; then echo 'ok fixture/internal/adapters/http/routes'; exit 0; fi
fi
exec "$REAL_GO" "$@"
''')
    go.chmod(0o755)
    env = dict(os.environ, PATH=f"{binary}:{os.environ['PATH']}", REAL_GO=real_go,
               GOFLAGS="-buildvcs=false -v", GOWORK="off")

    def run(arguments, **variables):
        return subprocess.run(arguments, cwd=fixture, env=dict(env, **variables),
                              text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)

    def shard(index, total=4, **variables):
        return run(["python3", str(helper), str(index), str(total)], **variables)

    def inventory(output):
        return collections.Counter(re.findall(r"^=== RUN\s+(\S+)", output, re.MULTILINE))

    baseline = run(["go", "test", "-race", "-count=1", "-timeout=20m", "./..."])
    assert baseline.returncode == 0, baseline.stdout
    expected = collections.Counter({
        "TestAlpha": 1, "TestAlpha/child": 1, "TestAlphaExtra": 1,
        "TestBravo": 1, "TestCharlie": 1, "TestDelta": 1, "TestZulu": 1,
        "FuzzAlpha": 1, "FuzzAlpha/seed#0": 1, "FuzzAlpha/seed#1": 1,
        "Example": 1, "TestOther": 1,
    })
    assert inventory(baseline.stdout) == expected, baseline.stdout
    actual = collections.Counter()
    for index in range(1, 5):
        result = shard(index)
        assert result.returncode == 0, result.stdout
        names = inventory(result.stdout)
        actual.update(names)
        assert result.stdout.count("MAIN\n") == 1, result.stdout  # Discovery output stays captured.
        assert names["TestOther"] == (index == 1), result.stdout
        assert ("fixture/checks" in result.stdout) == (index == 1), result.stdout
    assert actual == expected, (actual, expected)
    print("PASS: shard union equals full Go inventory, including subtests, fuzz seeds, examples and package checks")

    for arguments in [[], ["0", "4"], ["5", "4"], ["1", "0"], ["x", "4"], ["1", "9"], ["1", "4", "extra"]]:
        result = run(["python3", str(helper), *arguments])
        assert result.returncode == 2, (arguments, result.stdout)
    for variables, status in [({"FAIL_LIST": "1"}, 7), ({"FAIL_DISCOVERY": "1"}, 8), ({"EMPTY_DISCOVERY": "1"}, 2)]:
        result = shard(1, **variables)
        assert result.returncode == status, result.stdout
    # Sorted top-level names put TestZulu in shard 4; non-routes belong only to shard 1.
    for index, variables in [(4, {"FAIL_ROUTE": "1"}), (1, {"FAIL_OTHER": "1"}), (1, {"FAIL_ROUTE": "1"})]:
        result = shard(index, **variables)
        assert result.returncode == 1, result.stdout
        if index == 1:
            assert inventory(result.stdout)["TestOther"] == 1, result.stdout
            assert inventory(result.stdout)["TestBravo"] == 1, result.stdout
    (checks / "checks.go").write_text("package checks\nvar Value = missingSymbol\n")
    result = shard(1)
    assert result.returncode == 1 and "missingSymbol" in result.stdout, result.stdout
    print("PASS: invalid/empty shards, discovery errors, test failures and test-free package build failures stay red")
