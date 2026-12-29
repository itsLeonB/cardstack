#!/usr/bin/env python3
"""Run one routes shard; shard 1 also owns every other backend package.

Each CI job has its own database. Run local shards in sequence, never together.
"""

import argparse
import re
import subprocess
import sys


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("index", type=int, help="one-based shard index")
    parser.add_argument("total", type=int, help="number of shards")
    args = parser.parse_args()
    if not 1 <= args.index <= args.total:
        parser.error("require 1 <= index <= total")

    flags = ["-race", "-count=1", "-timeout=20m"]
    packages = subprocess.check_output(["go", "list", "./..."], text=True).splitlines()
    routes = [p for p in packages if p.endswith("/internal/adapters/http/routes")]
    if len(routes) != 1:
        parser.error("expected exactly one HTTP routes package")
    listing = subprocess.check_output(
        ["go", "test", *flags, "-list", ".", *routes], text=True
    )
    # Go discovers build-tagged tests, fuzz targets and examples; never split subtests.
    names = sorted(
        line for line in listing.splitlines()
        if re.fullmatch(r"(?:Test|Fuzz|Example)\w*", line)
    )
    if len(names) != len(set(names)):
        parser.error("duplicate names in routes discovery")
    if len(names) < args.total:
        parser.error("routes discovery would leave an empty shard")
    selected = names[args.index - 1::args.total]
    pattern = "^(" + "|".join(selected) + ")$"
    print(f"Routes shard {args.index}/{args.total}: {len(selected)}/{len(names)} tests", flush=True)
    status = subprocess.run(["go", "test", *flags, "-run", pattern, *routes]).returncode
    if args.index == 1:
        others = [p for p in packages if p not in routes]
        if others:
            result = subprocess.run(["go", "test", *flags, *others])
            if result.returncode:
                status = result.returncode
    return status


if __name__ == "__main__":
    try:
        sys.exit(main())
    except subprocess.CalledProcessError as error:
        sys.exit(error.returncode)
