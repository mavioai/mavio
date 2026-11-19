"""Export goldens for libs/jav from Peach's tests, with Peach as the oracle.

Peach's tests are unittest methods with their cases in code. This script reads
the test files listed in SOURCES by AST, evaluates the arguments of the calls to
the functions under test (literals, f-strings, loops over literals, simple
helpers), collects the real file names written in those files, runs Peach's own
functions on every input at the pinned commit, and writes JSONL lines
`{id, fn, input, output, origin}` into libs/jav/testdata/{code,variant,part,system}.

Run it with Peach's environment (docs/jav.md §16.2, tools/testport/README.md):

    UV_PROJECT_ENVIRONMENT=<venv> uv run --project <peach> --frozen \
        python tools/testport/peach/export.py --peach <peach>

The goldens are generated; never edit them by hand.
"""

from __future__ import annotations

import argparse
import ast
import builtins
import importlib
import json
import re
import subprocess
import sys
import tomllib
from collections.abc import Callable, Iterator
from pathlib import Path, PureWindowsPath
from typing import Any

REPO = Path(__file__).resolve().parents[3]
UPSTREAMS = REPO / "tools" / "testport" / "upstreams.toml"
DEFAULT_OUT = REPO / "libs" / "jav" / "testdata"
#: Inputs taken from one loop are capped, so a long range cannot flood a golden.
LOOP_LIMIT = 400

# The functions under test: the name a test calls them by, mapped to the golden
# function the call feeds. A file can bind the same name to another module
# (code_creators' classify), so the table is per file.
CODE_CALLS = {
    "normalise_code_key": "key",
    "is_jav_code": "is_code",
    "release_code_from_text": "text",
    "release_code_from_filename": "filename",
    "release_code_from_product": "product",
    "code_from_cid": "product",
    "release_identity": "identity",
    "same_release_code": "same",
    "code_query_variants": "variants",
    "is_korean_mib_code": "mib",
    "tokyo_hot_code": "tokyo_hot",
    "western_release_identity": "western",
    "is_repost_site_label": "repost",
    "without_store_prefix": "store",
    "is_code_body_stopword": "stopword",
    "scan_code": "release",
    "feeds.scan_code": "release",
    "is_uncensored_code": "uncensored_shape",
    "jav_edition_badges": "edition",
    "catalog_rules.jav_edition_badges": "edition",
    "jav_display_metadata": "edition",
    "rm_web.jav_display_metadata": "edition",
    "qualities": "edition",
    "part_marker": "marker",
    "rm_web.part_marker": "marker",
    "ordered_multipart_items": "order",
    "rm_web.ordered_multipart_items": "order",
    "fc2_collection_label": "fc2_label",
}
ROUTE_CALLS = {**CODE_CALLS, "classify": "classify"}
CREATOR_CALLS = {
    **CODE_CALLS,
    "audit.canonical_code": "text",
    "audit.code_from_filename": "filename",
    # A creator folder's name must not be read as a code (code_creators.judge).
    "audit.classify": "text",
    "code_creators.classify": "text",
}

#: (test file, calls, sweep file names, sweep release titles)
SOURCES: list[tuple[str, dict[str, str], bool, bool]] = [
    ("tests/test_jav_code_domain.py", ROUTE_CALLS, True, False),
    ("tests/test_clear_camera_filename_codes.py", CODE_CALLS, True, False),
    ("tests/test_code_creators.py", CREATOR_CALLS, True, False),
    ("tests/test_metadata_routes.py", ROUTE_CALLS, True, False),
    ("tests/test_magnet_chain.py", CODE_CALLS, False, True),
    ("tests/test_downloads_resource_search.py", CODE_CALLS, False, True),
    ("tests/test_feeds.py", {"feeds.scan_code": "release"}, False, False),
    ("tests/test_metadata_dmm.py", {"code_from_cid": "product"}, False, False),
    # The tests of parts and editions sit in the web module's tests.
    ("tests/test_rm_web.py", {
        "rm_web.part_marker": "marker",
        "rm_web.ordered_multipart_items": "order",
        "rm_web.jav_display_metadata": "edition",
        "badges": "edition",
    }, False, False),
]

#: Which directory each golden function goes to.
DIRECTORY = {
    "key": "code", "is_code": "code", "text": "code", "filename": "code", "product": "code",
    "identity": "code", "same": "code", "variants": "code", "mib": "code",
    "tokyo_hot": "code", "western": "code", "repost": "code", "store": "code",
    "stopword": "code", "release": "code", "release_match": "code",
    "edition": "variant",
    "marker": "part", "order": "part", "fc2_label": "part",
    "classify": "system", "uncensored_shape": "system",
}

VIDEO_NAME = re.compile(
    r"\.(?:mp4|m4v|mkv|avi|wmv|mov|ts|flv|rmvb|mpg|mpeg|m2ts|strm|iso|webm)$", re.I)
CODE_LIKE = re.compile(r"(?i)[a-z]{2,}[-_ ]?\d{2,}|fc2")


class Unsupported(Exception):
    """An expression the evaluator does not reduce to a value."""


class Alias:
    """A local name bound to a function under test (`badges = catalog_rules.jav_edition_badges`)."""

    def __init__(self, name: str) -> None:
        self.name = name


SAFE_BUILTINS = {
    name: getattr(builtins, name)
    for name in ("sorted", "reversed", "list", "tuple", "range", "enumerate", "zip", "str",
                 "int", "len", "set", "dict", "chr", "ord", "max", "min", "frozenset", "map")
}
SAFE_METHODS = {"lower", "upper", "replace", "strip", "rstrip", "lstrip", "items", "keys",
                "values", "join", "format", "split", "casefold", "title"}


def dotted(node: ast.expr) -> str:
    if isinstance(node, ast.Name):
        return node.id
    if isinstance(node, ast.Attribute):
        base = dotted(node.value)
        return f"{base}.{node.attr}" if base else ""
    return ""


class Module:
    """One test file: its module-level values and simple helpers, and the calls collected."""

    def __init__(self, path: Path, calls: dict[str, str]) -> None:
        self.path = path
        self.tree = ast.parse(path.read_text(encoding="utf-8"))
        self.calls = calls
        self.globals: dict[str, Any] = {}
        self.helpers: dict[str, ast.FunctionDef] = {}
        self.found: list[tuple[str, list[Any], dict[str, Any], int]] = []
        for statement in self.tree.body:
            if isinstance(statement, ast.FunctionDef) and not statement.name.startswith("test"):
                self.helpers[statement.name] = statement
            self.bind_statement(statement, self.globals)

    # ---- evaluation ----

    def eval(self, node: ast.expr, env: dict[str, Any]) -> Any:
        match node:
            case ast.Constant(value=value):
                return value
            case ast.JoinedStr(values=values):
                return "".join(self.eval(value, env) for value in values)
            case ast.FormattedValue(value=value, conversion=conversion, format_spec=spec):
                result = self.eval(value, env)
                if conversion == ord("r"):
                    result = repr(result)
                elif conversion == ord("s"):
                    result = str(result)
                return format(result, self.eval(spec, env) if spec else "")
            case ast.Tuple(elts=elts) | ast.List(elts=elts) | ast.Set(elts=elts):
                items: list[Any] = []
                for elt in elts:
                    if isinstance(elt, ast.Starred):
                        items.extend(self.eval(elt.value, env))
                    else:
                        items.append(self.eval(elt, env))
                if isinstance(node, ast.Tuple):
                    return tuple(items)
                return items if isinstance(node, ast.List) else set(items)
            case ast.Dict(keys=keys, values=values):
                result: dict[Any, Any] = {}
                for key, value in zip(keys, values, strict=True):
                    if key is None:
                        result.update(self.eval(value, env))
                    else:
                        result[self.eval(key, env)] = self.eval(value, env)
                return result
            case ast.Name(id=name):
                for scope in (env, self.globals):
                    if name in scope:
                        if isinstance(scope[name], Unsupported):
                            raise scope[name]
                        return scope[name]
                if name in SAFE_BUILTINS:
                    return SAFE_BUILTINS[name]
                raise Unsupported(name)
            case ast.BinOp(left=left, op=op, right=right):
                a, b = self.eval(left, env), self.eval(right, env)
                operations: dict[type, Callable[[Any, Any], Any]] = {
                    ast.Add: lambda x, y: x + y, ast.Sub: lambda x, y: x - y,
                    ast.Mult: lambda x, y: x * y, ast.Mod: lambda x, y: x % y,
                    ast.BitOr: lambda x, y: x | y, ast.Pow: lambda x, y: x**y,
                }
                if type(op) not in operations:
                    raise Unsupported(ast.dump(op))
                return operations[type(op)](a, b)
            case ast.UnaryOp(op=ast.USub(), operand=operand):
                return -self.eval(operand, env)
            case ast.UnaryOp(op=ast.Not(), operand=operand):
                return not self.eval(operand, env)
            case ast.Subscript(value=value, slice=index):
                return self.eval(value, env)[self.eval(index, env)]
            case ast.Slice(lower=lower, upper=upper, step=step):
                return slice(*(self.eval(part, env) if part else None for part in (lower, upper, step)))
            case ast.Attribute(value=value, attr=attr):
                base = self.eval(value, env)
                if type(base).__name__ != "module":
                    raise Unsupported(attr)
                return getattr(base, attr)
            case ast.IfExp(test=test, body=body, orelse=orelse):
                return self.eval(body if self.eval(test, env) else orelse, env)
            case ast.Compare(left=left, ops=ops, comparators=comparators):
                return self.compare(left, ops, comparators, env)
            case ast.BoolOp(op=op, values=values):
                result = None
                for value in values:
                    result = self.eval(value, env)
                    if isinstance(op, ast.And) and not result:
                        return result
                    if isinstance(op, ast.Or) and result:
                        return result
                return result
            case ast.ListComp() | ast.GeneratorExp() | ast.SetComp():
                items = [self.eval(node.elt, scope) for scope in self.comprehension(node.generators, env)]
                return set(items) if isinstance(node, ast.SetComp) else items
            case ast.DictComp(key=key, value=value, generators=generators):
                return {self.eval(key, scope): self.eval(value, scope)
                        for scope in self.comprehension(generators, env)}
            case ast.Call():
                return self.call(node, env)
            case _:
                raise Unsupported(type(node).__name__)

    def compare(self, left: ast.expr, ops: list[ast.cmpop], comparators: list[ast.expr],
                env: dict[str, Any]) -> bool:
        a = self.eval(left, env)
        for op, comparator in zip(ops, comparators, strict=True):
            b = self.eval(comparator, env)
            checks: dict[type, Callable[[Any, Any], bool]] = {
                ast.In: lambda x, y: x in y, ast.NotIn: lambda x, y: x not in y,
                ast.Eq: lambda x, y: x == y, ast.NotEq: lambda x, y: x != y,
                ast.Lt: lambda x, y: x < y, ast.LtE: lambda x, y: x <= y,
                ast.Gt: lambda x, y: x > y, ast.GtE: lambda x, y: x >= y,
            }
            if type(op) not in checks or not checks[type(op)](a, b):
                return False
            a = b
        return True

    def comprehension(self, generators: list[ast.comprehension],
                      env: dict[str, Any]) -> Iterator[dict[str, Any]]:
        if not generators:
            yield env
            return
        first, rest = generators[0], generators[1:]
        for value in self.eval(first.iter, env):
            scope = dict(env)
            self.bind(first.target, value, scope)
            if all(self.eval(condition, scope) for condition in first.ifs):
                yield from self.comprehension(rest, scope)

    def call(self, node: ast.Call, env: dict[str, Any]) -> Any:
        if any(isinstance(arg, ast.Starred) for arg in node.args):
            args: list[Any] = []
            for arg in node.args:
                if isinstance(arg, ast.Starred):
                    args.extend(self.eval(arg.value, env))
                else:
                    args.append(self.eval(arg, env))
        else:
            args = [self.eval(arg, env) for arg in node.args]
        if any(keyword.arg is None for keyword in node.keywords):
            raise Unsupported("**kwargs")
        kwargs = {keyword.arg: self.eval(keyword.value, env) for keyword in node.keywords
                  if keyword.arg is not None}
        func = node.func
        if isinstance(func, ast.Attribute):
            base = self.eval(func.value, env)
            if func.attr in SAFE_METHODS and isinstance(base, (str, dict, list)):
                return getattr(base, func.attr)(*args, **kwargs)
            if type(base).__name__ == "module":
                raise Unsupported(f"module call {func.attr}")
            raise Unsupported(func.attr)
        if isinstance(func, ast.Name):
            if func.id in self.helpers:
                return self.helper(self.helpers[func.id], args, kwargs)
            if func.id in SAFE_BUILTINS and func.id not in env:
                if "key" in kwargs:
                    raise Unsupported("key=")
                return SAFE_BUILTINS[func.id](*args, **kwargs)
        raise Unsupported(dotted(func) or type(func).__name__)

    def helper(self, definition: ast.FunctionDef, args: list[Any], kwargs: dict[str, Any]) -> Any:
        """A module-level helper whose body is one `return` (docstring aside)."""
        body = [statement for statement in definition.body
                if not (isinstance(statement, ast.Expr) and isinstance(statement.value, ast.Constant))]
        if len(body) != 1 or not isinstance(body[0], ast.Return) or body[0].value is None:
            raise Unsupported(definition.name)
        parameters = definition.args.posonlyargs + definition.args.args
        defaults = dict(zip([parameter.arg for parameter in parameters][-len(definition.args.defaults):],
                            definition.args.defaults, strict=True)) if definition.args.defaults else {}
        scope: dict[str, Any] = {}
        for index, parameter in enumerate(parameters):
            if index < len(args):
                scope[parameter.arg] = args[index]
            elif parameter.arg in kwargs:
                scope[parameter.arg] = kwargs[parameter.arg]
            elif parameter.arg in defaults:
                scope[parameter.arg] = self.eval(defaults[parameter.arg], {})
            else:
                raise Unsupported(f"{definition.name} missing {parameter.arg}")
        for parameter, default in zip(definition.args.kwonlyargs, definition.args.kw_defaults, strict=True):
            if parameter.arg in kwargs:
                scope[parameter.arg] = kwargs[parameter.arg]
            elif default is not None:
                scope[parameter.arg] = self.eval(default, {})
        return self.eval(body[0].value, scope)

    def bind(self, target: ast.expr, value: Any, env: dict[str, Any]) -> None:
        if isinstance(target, ast.Name):
            env[target.id] = value
        elif isinstance(target, (ast.Tuple, ast.List)):
            values = list(value)
            if len(values) != len(target.elts):
                raise Unsupported("unpack")
            for element, item in zip(target.elts, values, strict=True):
                self.bind(element, item, env)
        else:
            raise Unsupported("target")

    def forget(self, target: ast.expr, env: dict[str, Any], error: Unsupported) -> None:
        for name in ast.walk(target):
            if isinstance(name, ast.Name):
                env[name.id] = error

    # ---- statements ----

    def bind_statement(self, statement: ast.stmt, env: dict[str, Any]) -> None:
        """Bind what an assignment or import gives, so later expressions can use it."""
        if isinstance(statement, ast.Assign):
            source = dotted(statement.value)
            for target in statement.targets:
                if source in self.calls and isinstance(target, ast.Name):
                    env[target.id] = Alias(source)
                    continue
                try:
                    self.bind(target, self.eval(statement.value, env), env)
                except Unsupported as error:
                    self.forget(target, env, error)
                except Exception as error:  # noqa: BLE001 - an expression that raises is unsupported
                    self.forget(target, env, Unsupported(str(error)))
        elif isinstance(statement, ast.ImportFrom) and statement.module and statement.level == 0:
            try:
                module = importlib.import_module(statement.module)
            except Exception:  # noqa: BLE001 - test-only modules (support.*) need not import
                return
            for alias in statement.names:
                with_name = alias.asname or alias.name
                try:
                    env[with_name] = getattr(module, alias.name)
                except AttributeError:
                    try:
                        env[with_name] = importlib.import_module(f"{statement.module}.{alias.name}")
                    except Exception:  # noqa: BLE001
                        continue

    def run(self, statements: list[ast.stmt], env: dict[str, Any]) -> None:
        for statement in statements:
            match statement:
                case ast.For(target=target, iter=iterable, body=body, orelse=orelse):
                    self.collect(iterable, env)
                    try:
                        values = list(self.eval(iterable, env))[:LOOP_LIMIT]
                    except Exception:  # noqa: BLE001 - the loop's values are unknown
                        values = []
                    for value in values:
                        scope = dict(env)
                        try:
                            self.bind(target, value, scope)
                        except Unsupported:
                            continue
                        self.run(body, scope)
                    if not values:
                        scope = dict(env)
                        self.forget(target, scope, Unsupported("loop"))
                        self.run(body, scope)
                    self.run(orelse, env)
                case ast.With(items=items, body=body):
                    for item in items:
                        self.collect(item.context_expr, env)
                    self.run(body, env)
                case ast.If(test=test, body=body, orelse=orelse):
                    self.collect(test, env)
                    self.run(body, env)
                    self.run(orelse, env)
                case ast.Try(body=body, handlers=handlers, orelse=orelse, finalbody=final):
                    self.run(body, env)
                    for handler in handlers:
                        self.run(handler.body, env)
                    self.run(orelse, env)
                    self.run(final, env)
                case ast.FunctionDef() | ast.ClassDef() | ast.AsyncFunctionDef():
                    continue
                case _:
                    self.collect(statement, env)
                    self.bind_statement(statement, env)

    def collect(self, node: ast.AST, env: dict[str, Any]) -> None:
        for call in ast.walk(node):
            if not isinstance(call, ast.Call):
                continue
            name = dotted(call.func)
            bound = env.get(name) if isinstance(call.func, ast.Name) else None
            if isinstance(bound, Alias):
                name = bound.name
            if name not in self.calls:
                continue
            try:
                args = [self.eval(arg, env) for arg in call.args]
                kwargs = {keyword.arg: self.eval(keyword.value, env) for keyword in call.keywords
                          if keyword.arg is not None}
            except Exception:  # noqa: BLE001 - arguments computed at runtime are not collected
                continue
            self.found.append((self.calls[name], args, kwargs, call.lineno))

    def tests(self) -> Iterator[ast.FunctionDef]:
        for statement in self.tree.body:
            if isinstance(statement, ast.FunctionDef) and statement.name.startswith("test"):
                yield statement
            if isinstance(statement, ast.ClassDef):
                for member in statement.body:
                    if isinstance(member, ast.FunctionDef) and member.name.startswith("test"):
                        yield member

    def strings(self) -> Iterator[tuple[str, int]]:
        for node in ast.walk(self.tree):
            if isinstance(node, ast.Constant) and isinstance(node.value, str):
                yield node.value, node.lineno


class Goldens:
    """The golden lines by directory and function, without repeated inputs."""

    def __init__(self, commit: str) -> None:
        from peach import catalog_rules, feeds, metadata_routes, resource_search
        from peach.sources import dmm

        self.commit = commit
        self.rules = catalog_rules
        self.lines: dict[str, list[dict[str, Any]]] = {}
        self.seen: set[tuple[str, str]] = set()
        self.counter: dict[tuple[str, str], int] = {}
        rules = catalog_rules
        cid = re.compile(r"^(?:h_\d+|\d+)?[a-z]+\d+[a-z]*$")

        def product(value: Any) -> Any:
            # A DMM cid (lowercase, digits after the letters) names its release by
            # its letters and serial; any other product ID is a maker's code.
            text = str(value or "").strip()
            if cid.fullmatch(text):
                return dmm.code_from_cid(text) or None
            return feeds.scan_code(text, product=True)

        def edition(name: Any, code: Any) -> Any:
            return rules.jav_edition_badges(name, code)

        def order(items: Any) -> Any:
            return [item["id"] for item in rules.ordered_multipart_items(items)]

        def classify(code: Any, *hints: Any) -> Any:
            return metadata_routes.classify(code, *hints)

        def release_match(title: Any, code: Any) -> Any:
            # resource_search.candidate: the title names the release either way.
            return bool(rules.same_release_code(feeds.scan_code(title), code)
                        or rules.same_release_code(feeds.scan_code(title, product=True), code))

        self.functions: dict[str, Callable[..., Any]] = {
            "key": rules.normalise_code_key, "is_code": rules.is_jav_code,
            "text": rules.release_code_from_text, "filename": rules.release_code_from_filename,
            "product": product, "identity": rules.release_identity,
            "same": rules.same_release_code, "variants": lambda code: list(rules.code_query_variants(code)),
            "mib": rules.is_korean_mib_code, "tokyo_hot": rules.tokyo_hot_code,
            "western": rules.western_release_identity, "repost": rules.is_repost_site_label,
            "store": rules.without_store_prefix, "stopword": rules.is_code_body_stopword,
            "release": feeds.scan_code, "release_match": release_match,
            "uncensored_shape": rules.is_uncensored_code, "edition": edition,
            "marker": rules.part_marker, "order": order,
            "fc2_label": lambda name, code: rules.fc2_collection_label({"name": name, "code": code}),
            "classify": classify,
        }
        del resource_search  # imported so the matching rule above is the module's own

    def add(self, fn: str, args: list[Any], origin_file: str, line: int) -> None:
        """Run Peach's function on one input and keep the line, once per input."""
        if any(not isinstance(arg, (str, type(None), list, tuple, dict)) for arg in args):
            return
        if fn == "order":
            if not (isinstance(args[0], list) and all(isinstance(row, dict) for row in args[0])):
                return
        payload: Any = args[0] if len(args) == 1 and fn not in ("classify",) else list(args)
        if fn == "classify":
            payload = {"code": args[0] if args else None, "hints": list(args[1:])}
        elif fn in ("edition", "fc2_label", "release_match"):
            payload = {"name" if fn != "release_match" else "title": args[0], "code": args[1]}
        try:
            key = json.dumps(payload, ensure_ascii=False, sort_keys=True)
        except TypeError:
            return
        if (fn, key) in self.seen:
            return
        call_args = args if fn != "classify" else [payload["code"], *payload["hints"]]
        try:
            output = self.functions[fn](*call_args)
        except Exception as error:  # noqa: BLE001 - Peach raising is recorded as such
            output = {"error": type(error).__name__}
        self.seen.add((fn, key))
        stem = Path(origin_file).stem.removeprefix("test_")
        count = self.counter.get((fn, f"{stem}{line}"), 0) + 1
        self.counter[(fn, f"{stem}{line}")] = count
        self.lines.setdefault(fn, []).append({
            "id": f"{stem}/L{line}/{count}",
            "fn": fn,
            "input": payload,
            "output": list(output) if isinstance(output, tuple) else output,
            "origin": f"https://github.com/peach-mitao/peach/blob/{self.commit}/{origin_file}#L{line}",
        })

    def write(self, out: Path) -> dict[str, int]:
        counts: dict[str, int] = {}
        for directory in sorted(set(DIRECTORY.values())):
            target = out / directory
            target.mkdir(parents=True, exist_ok=True)
            for old in target.glob("*.jsonl"):
                old.unlink()
        for fn, lines in sorted(self.lines.items()):
            path = out / DIRECTORY[fn] / f"{fn}.jsonl"
            with path.open("w", encoding="utf-8", newline="\n") as stream:
                for line in lines:
                    stream.write(json.dumps(line, ensure_ascii=False) + "\n")
            counts[f"{DIRECTORY[fn]}/{fn}"] = len(lines)
        return counts


def first_args(fn: str, args: list[Any], kwargs: dict[str, Any]) -> list[list[Any]]:
    """The arguments of a collected call, as the golden function takes them."""
    if fn == "release" and kwargs.get("product"):
        fn = "product"
    match fn:
        case "same" | "edition" | "fc2_label":
            if fn == "edition" and len(args) == 3 and isinstance(args[1], list):
                return [[args[0], args[2]]]  # qualities(title, tags, code)
            return [args[:2]] if len(args) >= 2 else []
        case "classify":
            return [args]
        case "order":
            return [args[:1]] if args else []
        case _:
            return [args[:1]] if args else []


def peach_commit(checkout: Path) -> str:
    result = subprocess.run(["git", "-C", str(checkout), "rev-parse", "HEAD"],
                            check=True, capture_output=True, text=True)
    return result.stdout.strip()


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--peach", type=Path, required=True, help="a checkout of Peach")
    parser.add_argument("--out", type=Path, default=DEFAULT_OUT, help="libs/jav/testdata")
    options = parser.parse_args()

    upstreams = tomllib.loads(UPSTREAMS.read_text(encoding="utf-8"))["upstream"]
    commit = next(entry["commit"] for entry in upstreams if entry["name"] == "peach")
    actual = peach_commit(options.peach)
    if actual != commit:
        print(f"peach checkout is at {actual}, upstreams.toml pins {commit}", file=sys.stderr)
        return 1
    sys.path.insert(0, str(options.peach / "tests"))

    goldens = Goldens(commit)
    for relative, calls, sweep_names, sweep_titles in SOURCES:
        module = Module(options.peach / relative, calls)
        for test in module.tests():
            module.run(test.body, {})
        for fn, args, kwargs, line in module.found:
            golden = "product" if fn == "release" and kwargs.get("product") else fn
            for arguments in first_args(fn, args, kwargs):
                goldens.add(golden, arguments, relative, line)
        strings = list(module.strings())
        if sweep_names:
            # The real file names written in the tests, paths reduced to their names.
            for value, line in strings:
                if "\n" in value or not VIDEO_NAME.search(value):
                    continue
                name = PureWindowsPath(value).name
                code = goldens.rules.release_code_from_filename(name)
                goldens.add("filename", [name], relative, line)
                goldens.add("marker", [name], relative, line)
                goldens.add("edition", [name, code], relative, line)
                if code and code.startswith("FC2-"):
                    goldens.add("fc2_label", [name, code], relative, line)
        if sweep_titles:
            # Release titles and the codes searched for in the same file.
            titles = [(value, line) for value, line in strings
                      if CODE_LIKE.search(value) and len(value) <= 200 and "<" not in value
                      and "://" not in value and not re.fullmatch(r"[0-9a-f]{40}", value)]
            codes = sorted({value for value, _ in titles if goldens.rules.is_jav_code(value)
                            and goldens.rules.normalise_code_key(value) == value})
            for value, line in titles:
                goldens.add("release", [value], relative, line)
                for code in codes:
                    goldens.add("release_match", [value, code], relative, line)

    for name, count in goldens.write(options.out).items():
        print(f"{name}: {count}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
