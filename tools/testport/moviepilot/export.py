# MoviePilot's modules are imported from its checkout at run time and carry
# no types this repository can resolve, so the script is checked in basic mode.
# pyright: basic, reportMissingImports=false
"""Export goldens for libs/release from MoviePilot's tests, with MoviePilot as the oracle.

MoviePilot keeps its recognition cases in fixtures (tests/fixtures/recognition)
and in the calls of its tests (tests/domain/recognition). This script reads the
fixtures, evaluates the literal arguments of the tests' calls to MetaInfo,
MetaInfoPath, find_metainfo and ReleaseGroupsMatcher by AST (module constants,
local assignments, loops over literals, pytest parameters), runs MoviePilot's
own functions on every input at the recorded commit with its Rust accelerator
off and no global custom words, and writes JSONL lines
`{id, fn, input, output, origin}` into
libs/release/testdata/chinese/{names,descriptions,groups,rules,ids}
(docs/chinese.md §9.3).

Run it with MoviePilot's environment (tools/testport/README.md):

    UV_PROJECT_ENVIRONMENT=<venv> uv run --project <moviepilot> --frozen --no-sync \
        python tools/testport/moviepilot/export.py --moviepilot <moviepilot>

The goldens are generated; never edit them by hand.
"""

from __future__ import annotations

import argparse
import ast
import hashlib
import itertools
import json
import logging
import subprocess
import sys
import tomllib
from collections.abc import Iterator
from pathlib import Path
from typing import Any

REPO = Path(__file__).resolve().parents[3]
UPSTREAMS = REPO / "tools" / "testport" / "upstreams.toml"
DEFAULT_OUT = REPO / "libs" / "release" / "testdata" / "chinese"
FIXTURES = "tests/fixtures/recognition"
#: The tests whose calls are harvested.
TESTS = [
    "tests/domain/recognition/test_metainfo.py",
    "tests/domain/recognition/test_metainfo_custom_words.py",
    "tests/domain/recognition/test_release_group.py",
    "tests/domain/recognition/test_anime_source_metainfo.py",
    "tests/domain/recognition/test_metavideo_state.py",
]
#: The functions under test, by the name the tests call them.
CALLS = {
    "MetaInfo": "meta",
    "metainfo_module.MetaInfo": "meta",
    "MetaInfoPath": "meta_path",
    "metainfo_module.MetaInfoPath": "meta_path",
    "find_metainfo": "find_metainfo",
    "metainfo_module.find_metainfo": "find_metainfo",
    "ReleaseGroupsMatcher().match": "release_group",
    "matcher.match": "release_group",
}
#: Parameters of the functions under test, in order.
PARAMS = {
    "meta": ["title", "subtitle", "custom_words"],
    "meta_path": ["path", "custom_words"],
    "find_metainfo": ["title"],
    "release_group": ["title"],
}


#: Title rules of docs/chinese.md §4 that MoviePilot's tests do not cover, with
#: MoviePilot still the oracle; their origin is the code that applies them.
RULE_CASES: list[dict[str, Any]] = [
    {
        "title": "庆余年 第47集 2024 1080p WEB-DL H264 AAC-HHWEB",
        "custom_words": ["第 <> 集 >> EP-46"],
    },
    {
        "title": "庆余年 第47集 2024 1080p WEB-DL H264 AAC-HHWEB",
        "custom_words": ["庆余年 => 庆余年 第二季 && 第 <> 集 >> EP-46"],
    },
    {
        "title": "Some.Show.S01E05.1080p.WEB-DL.H264.AAC-CHDWEB.国语中字",
        "custom_words": ["国语中字"],
    },
    {
        "title": (
            "[喵萌奶茶屋&LoliHouse] Kusuriya no Hitorigoto - 29 "
            "[WebRip 1080p HEVC-10bit AAC][简繁内封字幕]"
        ),
        "custom_words": [
            "Kusuriya no Hitorigoto => 药屋少女的呢喃 {[tmdbid=220150;type=tv;s=2]}",
            "药屋少女的呢喃 <> \\[WebRip >> EP-24",
        ],
    },
    {
        "title": "The.Show.2019.S02E03.1080p.WEB-DL",
        "custom_words": ["(?i)the\\.show\\.2019 => The Show"],
    },
    {"title": "Old Name S01E10 1080p", "custom_words": ["Old Name => New Name", "S01 => S02"]},
    {"title": "Old Name S01E10 1080p", "custom_words": ["(unclosed => x"]},
    {"title": "Old Name E10 1080p", "custom_words": ["E <> 1080p >> EP*2"]},
]
WORDS = "app/domain/meta/words.py"


class Unsupported(Exception):
    """An expression the evaluator does not handle."""


def dotted(node: ast.expr) -> str:
    """Return the dotted name of a call's function, e.g. metainfo_module.MetaInfo."""
    if isinstance(node, ast.Name):
        return node.id
    if isinstance(node, ast.Attribute):
        return f"{dotted(node.value)}.{node.attr}"
    if isinstance(node, ast.Call) and not node.args and not node.keywords:
        return f"{dotted(node.func)}()"
    return ""


def evaluate(node: ast.expr, env: dict[str, Any]) -> Any:
    """Evaluate a literal-like expression in env."""
    match node:
        case ast.Constant():
            return node.value
        case ast.Name():
            if node.id in env:
                return env[node.id]
            if node.id == "None":
                return None
            raise Unsupported(node.id)
        case ast.List() | ast.Tuple():
            items = [evaluate(e, env) for e in node.elts]
            return items if isinstance(node, ast.List) else tuple(items)
        case ast.Dict():
            return {
                evaluate(k, env): evaluate(v, env)
                for k, v in zip(node.keys, node.values, strict=True)
                if k
            }
        case ast.JoinedStr():
            parts = []
            for value in node.values:
                if isinstance(value, ast.FormattedValue):
                    item = evaluate(value.value, env)
                    spec = evaluate(value.format_spec, env) if value.format_spec else ""
                    parts.append(format(item, spec))
                else:
                    parts.append(evaluate(value, env))
            return "".join(parts)
        case ast.BinOp(op=ast.Add()):
            return evaluate(node.left, env) + evaluate(node.right, env)
        case ast.BinOp(op=ast.Mod()):
            return evaluate(node.left, env) % evaluate(node.right, env)
        case ast.Subscript():
            return evaluate(node.value, env)[evaluate(node.slice, env)]
        case ast.Call(func=ast.Name(id="Path"), args=[arg]):
            return str(evaluate(arg, env))
        case ast.Call(func=ast.Attribute(value=obj, attr="replace"), args=[old, new]):
            return evaluate(obj, env).replace(evaluate(old, env), evaluate(new, env))
        case _:
            raise Unsupported(ast.dump(node)[:60])


def bind(target: ast.expr, value: Any, env: dict[str, Any]) -> None:
    """Bind an assignment target, unpacking tuples."""
    if isinstance(target, ast.Name):
        env[target.id] = value
    elif isinstance(target, (ast.Tuple, ast.List)):
        for t, v in zip(target.elts, value, strict=True):
            bind(t, v, env)
    else:
        raise Unsupported("target")


def parametrize(func: ast.FunctionDef, env: dict[str, Any]) -> list[dict[str, Any]]:
    """Return every combination of a test's literal pytest parameters."""
    axes: list[list[dict[str, Any]]] = []
    for deco in func.decorator_list:
        if not (isinstance(deco, ast.Call) and dotted(deco.func) == "pytest.mark.parametrize"):
            continue
        names_node, values_node = deco.args[:2]
        names = evaluate(names_node, env)
        names = [n.strip() for n in names.split(",")] if isinstance(names, str) else list(names)
        if not isinstance(values_node, (ast.List, ast.Tuple)):
            raise Unsupported("parameters")
        axis = []
        for item in values_node.elts:
            if isinstance(item, ast.Call) and dotted(item.func) == "pytest.param":
                value = tuple(evaluate(a, env) for a in item.args)
                value = value if len(names) > 1 else value[0]
            else:
                value = evaluate(item, env)
            axis.append(
                dict(zip(names, value, strict=True)) if len(names) > 1 else {names[0]: value}
            )
        axes.append(axis)
    return [
        {k: v for part in combo for k, v in part.items()} for combo in itertools.product(*axes)
    ] or [{}]


class Harvest:
    """Collects the evaluable calls to the functions under test in one test file."""

    def __init__(self, path: Path, rel: str) -> None:
        self.rel = rel
        self.tree = ast.parse(path.read_text(encoding="utf-8"))
        self.calls: list[tuple[str, str, int, dict[str, Any]]] = []
        self.skipped = 0

    def run(self) -> list[tuple[str, str, int, dict[str, Any]]]:
        env: dict[str, Any] = {}
        for stmt in self.tree.body:
            if isinstance(stmt, ast.Assign):
                try:
                    value = evaluate(stmt.value, env)
                    for target in stmt.targets:
                        bind(target, value, env)
                except Unsupported:
                    pass
        for stmt in self.tree.body:
            if isinstance(stmt, ast.FunctionDef) and stmt.name.startswith("test_"):
                try:
                    combos = parametrize(stmt, env)
                except Unsupported, ValueError, TypeError:
                    combos = [{}]
                for combo in combos:
                    self.block(stmt.body, {**env, **combo}, stmt.name)
        return self.calls

    def block(self, body: list[ast.stmt], env: dict[str, Any], test: str) -> None:
        for stmt in body:
            if isinstance(stmt, ast.For):
                try:
                    items = evaluate(stmt.iter, env)
                except Unsupported:
                    self.scan(stmt, env, test)
                    continue
                for item in items:
                    local = dict(env)
                    bind(stmt.target, item, local)
                    self.block(stmt.body, local, test)
                continue
            if isinstance(stmt, ast.With):
                self.block(stmt.body, env, test)
                continue
            if isinstance(stmt, (ast.If, ast.Try)):
                self.block(stmt.body, env, test)
                continue
            self.scan(stmt, env, test)
            if isinstance(stmt, ast.Assign):
                try:
                    value = evaluate(stmt.value, env)
                    for target in stmt.targets:
                        bind(target, value, env)
                except Unsupported:
                    pass

    def scan(self, stmt: ast.stmt, env: dict[str, Any], test: str) -> None:
        for node in ast.walk(stmt):
            if not isinstance(node, ast.Call):
                continue
            fn = CALLS.get(dotted(node.func))
            if not fn:
                continue
            try:
                args = {
                    name: evaluate(a, env) for name, a in zip(PARAMS[fn], node.args, strict=False)
                }
                for kw in node.keywords:
                    if kw.arg in PARAMS[fn]:
                        args[kw.arg] = evaluate(kw.value, env)
            except Unsupported:
                self.skipped += 1
                continue
            if any(k not in PARAMS[fn] for k in args) or not args:
                continue
            self.calls.append((fn, test, node.lineno, args))


def snapshot(meta: Any) -> dict[str, Any]:
    """Return a MetaBase as the golden's output, without its inputs."""
    from app.domain.meta.metabase import MetaInfoSnapshot

    out = MetaInfoSnapshot.from_meta(meta).to_dict()
    out["apply_words"] = list(out["apply_words"])
    out["season_episode"] = meta.season_episode
    out["season_list"] = meta.season_list
    out["episode_list"] = meta.episode_list
    for key in ("title", "subtitle", "isfile"):
        out.pop(key, None)
    return out


def oracle(fn: str, args: dict[str, Any]) -> Any:
    """Run MoviePilot's function under test on args."""
    from app.domain.meta.releasegroup import ReleaseGroupsMatcher
    from app.domain.metainfo import MetaInfo, MetaInfoPath, find_metainfo

    match fn:
        case "meta":
            return snapshot(
                MetaInfo(args["title"], args.get("subtitle"), custom_words=args.get("custom_words"))
            )
        case "meta_path":
            return snapshot(MetaInfoPath(Path(args["path"]), custom_words=args.get("custom_words")))
        case "find_metainfo":
            title, info = find_metainfo(args["title"])
            info = {k: (v.value if hasattr(v, "value") else v) for k, v in info.items()}
            return {"title": title, "metainfo": info}
        case "release_group":
            return {"group": ReleaseGroupsMatcher().match(args["title"])}
    raise ValueError(fn)


def has_rules(args: dict[str, Any]) -> bool:
    """Report whether a case carries custom words beyond MoviePilot's no-op "#"."""
    words = args.get("custom_words")
    return bool(words) and words != ["#"]


def purpose(fn: str, args: dict[str, Any], output: Any) -> str:
    """Return the golden folder a case belongs to."""
    if fn == "release_group":
        return "groups"
    if has_rules(args):
        return "rules"
    if fn == "find_metainfo" or (isinstance(output, dict) and output.get("media_id")):
        return "ids"
    if args.get("subtitle"):
        return "descriptions"
    return "names"


def case_id(source: str, fn: str, args: dict[str, Any]) -> str:
    """Return a case's ID: its source and a hash of its input, stable when cases move."""
    digest = hashlib.sha1(
        json.dumps([fn, args], ensure_ascii=False, sort_keys=True).encode()
    ).hexdigest()
    return f"{source}-{digest[:10]}"


def fixture_cases(root: Path) -> Iterator[tuple[str, str, int, dict[str, Any]]]:
    """Yield the cases of the recognition fixtures with their lines."""
    from tests.fixtures.recognition.releasegroups import release_group_cases
    from tests.fixtures.recognition.titles import meta_cases

    lines = (root / FIXTURES / "titles.py").read_text(encoding="utf-8").splitlines()
    starts = [
        i + 1 for i, line in enumerate(lines) if line.lstrip().startswith(('"title":', '"path":'))
    ]
    for case, line in zip(meta_cases, starts, strict=True):
        if case.get("path"):
            yield "meta_path", "titles", line, {"path": case["path"], "custom_words": ["#"]}
        else:
            args = {
                "title": case["title"],
                "subtitle": case.get("subtitle") or "",
                "custom_words": ["#"],
            }
            yield "meta", "titles", line, args

    lines = (root / FIXTURES / "releasegroups.py").read_text(encoding="utf-8").splitlines()
    for site in release_group_cases:
        for item in site["groups"]:
            needle = json.dumps(item["title"], ensure_ascii=False)
            line = next((i + 1 for i, text in enumerate(lines) if needle in text), 1)
            yield "release_group", f"releasegroups-{site['domain']}", line, {"title": item["title"]}


def check_commit(root: Path) -> str:
    """Return the checkout's commit, exiting unless it is the one upstreams.toml records."""
    upstreams = tomllib.loads(UPSTREAMS.read_text(encoding="utf-8"))["upstream"]
    want = next(u for u in upstreams if u["name"] == "moviepilot")
    got = subprocess.run(
        ["git", "-C", str(root), "rev-parse", "HEAD"], capture_output=True, text=True, check=True
    ).stdout.strip()
    if got != want["commit"]:
        sys.exit(f"MoviePilot checkout is at {got}, upstreams.toml records {want['commit']}")
    return got


def configure() -> None:
    """Turn MoviePilot's Rust accelerator and global custom words and groups off."""
    from app.domain import metainfo as metainfo_module
    from app.domain.meta import releasegroup as releasegroup_module
    from app.domain.meta import words as words_module

    logging.disable(logging.CRITICAL)
    metainfo_module.get_metainfo_accelerator = lambda: None
    words_module.configure_custom_words_provider(lambda: [])
    releasegroup_module.configure_release_groups_provider(lambda: ())


def main() -> None:
    parser = argparse.ArgumentParser(description=(__doc__ or "").splitlines()[0])
    parser.add_argument("--moviepilot", required=True, type=Path, help="checkout of MoviePilot")
    parser.add_argument("--out", type=Path, default=DEFAULT_OUT)
    args = parser.parse_args()

    root = args.moviepilot.expanduser().resolve()
    commit = check_commit(root)
    sys.path.insert(0, str(root))
    configure()

    cases: list[tuple[str, str, str, int, dict[str, Any]]] = []
    for fn, source, line, inputs in fixture_cases(root):
        cases.append((fn, source, f"{FIXTURES}/{source.split('-')[0]}.py", line, inputs))
    for inputs in RULE_CASES:
        cases.append(("meta", "words", WORDS, 1, inputs))
    skipped = 0
    for rel in TESTS:
        harvest = Harvest(root / rel, rel)
        for fn, test, line, inputs in harvest.run():
            cases.append((fn, test.removeprefix("test_"), rel, line, inputs))
        skipped += harvest.skipped

    goldens: dict[str, dict[str, dict[str, Any]]] = {}
    for fn, source, rel, line, inputs in cases:
        inputs = {k: v for k, v in inputs.items() if v not in (None, "")}
        if PARAMS[fn][0] not in inputs:
            continue
        cid = case_id(source, fn, inputs)
        output = oracle(fn, inputs)
        folder = purpose(fn, inputs, output)
        goldens.setdefault(folder, {}).setdefault(
            cid,
            {
                "id": cid,
                "fn": fn,
                "input": inputs,
                "output": output,
                "origin": f"https://github.com/jxxghp/MoviePilot/blob/{commit}/{rel}#L{line}",
            },
        )

    for folder in ("names", "descriptions", "groups", "rules", "ids"):
        out = args.out / folder
        out.mkdir(parents=True, exist_ok=True)
        rows = sorted(goldens.get(folder, {}).values(), key=lambda r: r["id"])
        with (out / "cases.jsonl").open("w", encoding="utf-8") as f:
            for row in rows:
                f.write(json.dumps(row, ensure_ascii=False, sort_keys=True) + "\n")
        print(f"{folder}: {len(rows)} case(s)")
    print(f"calls not evaluated: {skipped}")


if __name__ == "__main__":
    main()
