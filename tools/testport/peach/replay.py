"""Copy Peach's source recordings into plugins/scraper-jav/testdata/replay.

A recording keeps one query of one site: its requests, its responses and its
outcome on the day it was recorded (docs/jav.md §16.2). Each copy gains an
`origin`, a GitHub permalink to the recording at the commit upstreams.toml
pins; nothing else changes. It needs no Python environment of Peach's:

    python3 tools/testport/peach/replay.py --peach ~/src/peach

The copies are generated; never edit them by hand.
"""

from __future__ import annotations

import argparse
import json
import subprocess
import sys
import tomllib
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
UPSTREAMS = REPO / "tools" / "testport" / "upstreams.toml"
DEFAULT_OUT = REPO / "plugins" / "scraper-jav" / "testdata" / "replay"
FIXTURES = Path("tests") / "fixtures" / "source-replay"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--peach", type=Path, required=True, help="a checkout of Peach")
    parser.add_argument("--out", type=Path, default=DEFAULT_OUT)
    options = parser.parse_args()

    upstream = next(e for e in tomllib.loads(UPSTREAMS.read_text(encoding="utf-8"))["upstream"]
                    if e["name"] == "peach")
    actual = subprocess.run(["git", "-C", str(options.peach), "rev-parse", "HEAD"],
                            check=True, capture_output=True, text=True).stdout.strip()
    if actual != upstream["commit"]:
        print(f"peach checkout is at {actual}, upstreams.toml pins {upstream['commit']}", file=sys.stderr)
        return 1
    count = 0
    for path in sorted((options.peach / FIXTURES).glob("*/*.json")):
        relative = path.relative_to(options.peach).as_posix()
        data = json.loads(path.read_text(encoding="utf-8"))
        data = {"origin": f"{upstream['repository']}/blob/{upstream['commit']}/{relative}", **data}
        out = options.out / path.parent.name / path.name
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text(json.dumps(data, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
        count += 1
    print(f"{count} recordings into {options.out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
