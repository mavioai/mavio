"""Report what changed upstream since the commits upstreams.toml records.

Every upstream Mavio ports from is recorded in upstreams.toml with the commit
ported from, and, for those followed file by file, the branch followed and the
upstream paths ported (docs/chinese.md §9 for MoviePilot). This script reads a
checkout of an upstream and lists the commits of the followed branch since the
recorded commit that touch those paths, so that following an upstream starts
from what changed rather than from its whole log:

    python tools/testport/upstreams.py status --checkout moviepilot=~/src/MoviePilot
    python tools/testport/upstreams.py changes moviepilot --checkout ~/src/MoviePilot --fetch --stat

A checkout is given as --checkout, or as $MAVIO_<NAME> (e.g. $MAVIO_MOVIEPILOT,
with "-" written "_"). The script only reads the checkout, except that --fetch
runs `git fetch` in it.
"""

from __future__ import annotations

import argparse
import os
import subprocess
import sys
import tomllib
from pathlib import Path
from typing import Any

REPO = Path(__file__).resolve().parents[2]
UPSTREAMS = REPO / "tools" / "testport" / "upstreams.toml"


def load() -> dict[str, dict[str, Any]]:
    """Return the upstreams of upstreams.toml by name."""
    upstreams = tomllib.loads(UPSTREAMS.read_text(encoding="utf-8"))["upstream"]
    return {u["name"]: u for u in upstreams}


def env_name(name: str) -> str:
    """Return the environment variable naming an upstream's checkout."""
    return "MAVIO_" + name.upper().replace("-", "_")


def env_checkout(name: str) -> str | None:
    """Return the checkout $MAVIO_<NAME> names, or None."""
    return os.environ.get(env_name(name))


def git(checkout: Path, *args: str) -> str:
    """Run git in checkout and return its output; exit on failure."""
    result = subprocess.run(
        ["git", "-C", str(checkout), *args],
        capture_output=True,
        text=True,
        check=False,
    )
    if result.returncode != 0:
        sys.exit(f"git {' '.join(args)} failed in {checkout}: {result.stderr.strip()}")
    return result.stdout


def target_ref(upstream: dict[str, Any], to: str | None) -> str:
    """Return the ref changes are listed up to: --to, else the followed branch on origin."""
    if to:
        return to
    branch = upstream.get("branch")
    return f"origin/{branch}" if branch else "origin/HEAD"


def repo_path(url: str) -> str:
    """Return a GitHub URL's owner/name in lower case, for SSH and HTTPS URLs alike."""
    url = url.strip().lower().removesuffix(".git")
    return url.removeprefix("git@github.com:").removeprefix("https://github.com/")


def check_checkout(name: str, upstream: dict[str, Any], checkout: Path) -> None:
    """Exit unless checkout is a clone of the upstream holding the recorded commit."""
    if not (checkout / ".git").exists():
        sys.exit(f"{checkout} is not a git checkout of {name}")
    remote = repo_path(git(checkout, "remote", "get-url", "origin"))
    want = repo_path(upstream["repository"])
    if remote != want:
        sys.exit(f"{checkout} is a clone of {remote}, not {want}")
    git(checkout, "cat-file", "-e", upstream["commit"] + "^{commit}")


def changes(name: str, upstream: dict[str, Any], checkout: Path, to: str | None, stat: bool) -> int:
    """Print the commits since the recorded one touching the ported paths; return their count."""
    ref = target_ref(upstream, to)
    paths = upstream.get("paths", [])
    span = f"{upstream['commit']}..{ref}"
    log = git(checkout, "log", "--no-merges", "--format=%h %as %s", span, "--", *paths).strip()
    count = len(log.splitlines()) if log else 0
    touching = f" touching {len(paths)} path(s)" if paths else ""
    print(f"{name}: {count} commit(s) in {span}{touching}")
    if log:
        print(log)
    if stat and count:
        print()
        print(git(checkout, "diff", "--stat", upstream["commit"], ref, "--", *paths).rstrip())
    return count


def main() -> None:
    upstreams = load()
    parser = argparse.ArgumentParser(description=(__doc__ or "").splitlines()[0])
    sub = parser.add_subparsers(dest="command", required=True)

    status = sub.add_parser("status", help="count the changes of every upstream with a checkout")
    status.add_argument("--checkout", action="append", default=[], metavar="NAME=DIR")
    status.add_argument("--fetch", action="store_true", help="git fetch each checkout first")

    change = sub.add_parser("changes", help="list the changes of one upstream")
    change.add_argument("name", choices=sorted(upstreams))
    change.add_argument("--checkout", metavar="DIR")
    change.add_argument("--to", metavar="REF", help="list up to REF (default origin/<branch>)")
    change.add_argument("--fetch", action="store_true", help="git fetch the checkout first")
    change.add_argument("--stat", action="store_true", help="also print the diffstat of the paths")

    args = parser.parse_args()

    if args.command == "changes":
        upstream = upstreams[args.name]
        folder = args.checkout or env_checkout(args.name)
        if not folder:
            sys.exit(f"no checkout of {args.name}: pass --checkout or set {env_name(args.name)}")
        checkout = Path(folder).expanduser()
        if args.fetch:
            git(checkout, "fetch", "--quiet", "origin")
        check_checkout(args.name, upstream, checkout)
        changes(args.name, upstream, checkout, args.to, args.stat)
        return

    given: dict[str, str] = {}
    for item in args.checkout:
        name, sep, folder = item.partition("=")
        if not sep or name not in upstreams:
            sys.exit(f"want NAME=DIR with NAME one of {', '.join(sorted(upstreams))}, got {item!r}")
        given[name] = folder
    for name, upstream in upstreams.items():
        folder = given.get(name) or env_checkout(name)
        if not folder:
            print(f"{name}: no checkout, skipped")
            continue
        checkout = Path(folder).expanduser()
        if args.fetch:
            git(checkout, "fetch", "--quiet", "origin")
        check_checkout(name, upstream, checkout)
        ref = target_ref(upstream, None)
        paths = upstream.get("paths", [])
        span = f"{upstream['commit']}..{ref}"
        log = git(checkout, "log", "--no-merges", "--format=%h", span, "--", *paths)
        print(f"{name}: {len(log.split())} commit(s) since {upstream['commit'][:9]} on {ref}")


if __name__ == "__main__":
    main()
