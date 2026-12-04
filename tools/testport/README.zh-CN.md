# testport

> [English](README.md) | 简体中文

从 Jellyfin、Sonarr、Radarr、Prowlarr、Bazarr、Lingarr 与 Whisparr 的仓库中提取参数化测试用例与测试资产，写入 Mavio 各库的 `testdata/` 目录；并从 Peach 导出 golden。格式与规则见 `docs/testing.zh-CN.md` §2。

```bash
# 在 tools/testport 下
go run ./cmd/testport -checkout jellyfin=~/src/jellyfin -only libs/naming   # 移植一个目标
go run ./cmd/testport -checkout sonarr=~/src/sonarr -checkout radarr=~/src/radarr -only libs/release
go run ./cmd/testport -dry-run                                              # 统计，不写文件；仓库路径取自 $MAVIO_<NAME>
```

`mapping.json` 列出各来源仓库，每个来源把自己的测试工程、测试数据目录与常量文件映射到 Mavio 的目标位置，匹配时取最长的源路径。来源仓库路径用 `-checkout <name>=<dir>` 或 `$MAVIO_<NAME>`（如 `$MAVIO_JELLYFIN`）给出；没有给出路径的来源会被跳过。

- `internal/csharp`：C# 词法分析器，以及覆盖 xUnit 与 NUnit 测试所用声明与表达式子集的解析器。
- `internal/python`：Python 词法分析器，以及读取 pytest 模块中测试函数、装饰器与字面量值的读取器。
- `extract.go`：把 xUnit 的 `[Theory]` / `[Fact]` 与 NUnit 的 `[TestCase]` / `[TestCaseSource]` / `[Test]` 方法转换为用例。
- `pytest.go`：把 pytest 的 `test*` 函数转换为用例：带 `@pytest.mark.parametrize` 的为 theory（叠加的标记取其笛卡尔积，`pytest.param` 带其标记），其余为 fact，并记录 `skip`、`skipif` 与 `xfail` 的原因。
- `port.go`：应用映射，写出用例文件，复制资产并生成 `SOURCES.json`（每条资产映射可按文件名包含与排除文件），提取所映射 C# 文件中的 `const` 字段。

## Peach golden

Peach 的测试把用例写在代码里，因此改以 Peach 为准（`docs/jav.zh-CN.md` §16.2）：`peach/export.py` 按 AST 读取 Peach 的测试文件，收集被测函数调用的参数与测试中写出的文件名，用 Peach 自己的函数计算输出，写成 JSONL 行 `{id, fn, input, output, origin}`，放入 `libs/jav/testdata/{code,variant,part,system}/<fn>.jsonl`。`origin` 是指向测试所在行的 GitHub 永久链接。脚本在 `upstreams.toml` 记录的提交上的 Peach 仓库中运行，提交不符时拒绝：

```bash
# 在仓库根目录下；虚拟环境放在 Peach 仓库之外
UV_PROJECT_ENVIRONMENT=/tmp/peach-venv uv run --project ~/src/peach --frozen \
    python tools/testport/peach/export.py --peach ~/src/peach
```

## 跟进上游

`upstreams.py` 列出上游自登记提交以来的变化：对在 `upstreams.toml` 中有 `branch` 与 `paths` 的上游（如 MoviePilot，见 `docs/chinese.zh-CN.md` §9），列出该分支上触及这些路径的提交：

```bash
# 在仓库根目录；也可用 $MAVIO_<NAME> 指定检出
mise exec -- python tools/testport/upstreams.py status --checkout moviepilot=~/src/MoviePilot --fetch
mise exec -- python tools/testport/upstreams.py changes moviepilot --checkout ~/src/MoviePilot --stat
```

`upstreams.toml` 记录移植所依据的每个上游提交。跟进上游时修改其提交、重新导出，对照 golden 的差异与上游在相关文件上的 `git log <old>..<new>`，在同一提交中移植代码。golden 从不手工修改；`libs/jav` 对不匹配的用例按 ID 跳过并写明原因。
