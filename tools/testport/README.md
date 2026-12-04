# testport

> English | [简体中文](README.zh-CN.md)

Extracts parameterized test cases and test assets from checkouts of Jellyfin, Sonarr, Radarr, Prowlarr, Bazarr, Lingarr and Whisparr into Mavio's `testdata/` directories, and exports goldens from Peach. See `docs/testing.md` §2 for the format and rules.

```bash
# in tools/testport
go run ./cmd/testport -checkout jellyfin=~/src/jellyfin -only libs/naming   # port one target
go run ./cmd/testport -checkout sonarr=~/src/sonarr -checkout radarr=~/src/radarr -only libs/release
go run ./cmd/testport -dry-run                                              # report counts, checkouts from $MAVIO_<NAME>
```

`mapping.json` lists the source repositories; each maps its test projects, test data directories and constant files to Mavio targets, and the longest matching source wins. A source's checkout is given as `-checkout <name>=<dir>` or `$MAVIO_<NAME>` (e.g. `$MAVIO_JELLYFIN`); sources without a checkout are skipped.

- `internal/csharp`: a C# lexer and a parser for the subset of declarations and expressions used in xUnit and NUnit tests.
- `internal/python`: a Python tokenizer, and a reader of the test functions, decorators and literal values of pytest modules.
- `extract.go`: turns xUnit `[Theory]` / `[Fact]` and NUnit `[TestCase]` / `[TestCaseSource]` / `[Test]` methods into cases.
- `pytest.go`: turns pytest `test*` functions into cases: `@pytest.mark.parametrize` (stacked marks as their product, `pytest.param` with its marks) as theories, the rest as facts, with the reasons of `skip`, `skipif` and `xfail`.
- `port.go`: applies the mapping, writes case files, copies assets with `SOURCES.json` (each asset mapping can include and exclude files by name) and extracts the `const` fields of the mapped C# files.

## Peach goldens

Peach's tests keep their cases in code, so Peach is the oracle instead (`docs/jav.md` §16.2): `peach/export.py` reads Peach's test files by AST, collects the arguments of the calls to the functions under test and the file names written in the tests, runs Peach's own functions on them, and writes JSONL lines `{id, fn, input, output, origin}` into `libs/jav/testdata/{code,variant,part,system}/<fn>.jsonl`. `origin` is a GitHub permalink to the test line. It runs on a checkout of Peach at the commit `upstreams.toml` records, and refuses another:

```bash
# in the repository root; the environment is kept out of the Peach checkout
UV_PROJECT_ENVIRONMENT=/tmp/peach-venv uv run --project ~/src/peach --frozen \
    python tools/testport/peach/export.py --peach ~/src/peach
```

## Following upstreams

`upstreams.py` lists what changed upstream since the recorded commit: for an upstream with a `branch` and `paths` in `upstreams.toml`, such as MoviePilot (`docs/chinese.md` §9), the commits of that branch touching those paths:

```bash
# in the repository root; $MAVIO_<NAME> may name a checkout instead
mise exec -- python tools/testport/upstreams.py status --checkout moviepilot=~/src/MoviePilot --fetch
mise exec -- python tools/testport/upstreams.py changes moviepilot --checkout ~/src/MoviePilot --stat
```

`upstreams.toml` records the commit of every upstream ported from. To follow one, change its commit, export again, and read the goldens' diff with upstream's `git log <old>..<new>` on the files concerned; port the code in the same commit. The goldens are never edited by hand; `libs/jav` skips the cases it does not match by ID, with a reason.
