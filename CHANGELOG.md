# Changelog

本仓库遵循三段式语义化版本规范（`MAJOR.MINOR.PATCH`），每次发版同步打对应 `vX.Y.Z` Git 标签并在本文件记录面向下游的变更摘要。

## [0.11.1] - 2027-01-02

- 根治 `common/cilogs` 在 Windows NTFS 高并发下创建/删除锁文件触发 `STATUS_DELETE_PENDING`（`Access is denied`）的竞态缺陷：
  - 将 `.archive.lock` 互斥机制由易失创建-删除模式升级为持久锁文件 + 操作系统原生独占文件锁（Windows 使用 `kernel32.dll` `LockFileEx`/`UnlockFileEx`，Unix 使用 `syscall.Flock`），同步消除过期锁清理竞态并在进程异常终止时由内核自动释放；
  - 补充高并发互斥、上下文取消与确定性超时回归单测 `TestWithArchiveLockHighContentionCancelAndTimeout`。

## [0.11.0] - 2027-01-02

- 新增云端测试与发版运行日志**本机 100 次滚动档案**能力（纯标准库 Go 零依赖）：
  - 新增公共包 `common/cilogs` 与独立命令行 `cmd/ci-logs`（注册为 `eucli-run.json` 动作 `ci-logs-sync`）：增量拉取全部云端工作流（涵盖 CI 与发版）最近 100 次已完成运行的结构化作业/步骤耗时元数据（`meta.json`）、完整原始日志（`full.log`）与按时间倒序汇总索引（`index.json`），超量自动滚动淘汰最旧场次；
  - 双形态自适应落点 + 自包含忽略：普通单仓自动解析至主仓公共根 `.ci-logs/`（切分支与临时工作树均不丢日志），多分支并行开发空间（`xxx-dev-space/`）自动解析至外层共享目录 `runtime/ci-logs/`（删退役工作树不丢日志）；首次落盘自动生成局部 `.gitignore`（`*`）彻底防入库；
  - 扩展 `common/ciroute`（`OnRunComplete` 回调）与 `cmd/ci-route`（默认开启、可用 `--no-archive` 显式关闭）：本机盯盘云端运行结束后自动顺手归档当次运行日志，同时不影响原始 CI 退出码。
- 统一全仓忽略名单单一事实源：`common/toolutil` 忽略目录表新增 `.ci-logs`，并将 `verify-static-lint` 与 `verify-test-system`（`SIZE-01`）统一收口至 `toolutil.IsIgnoredWalkDir`（同步根治 `.dev-workspace` 与 `.ci-logs` 漏跳竞态）；同步在 `.gitleaks.toml` 与根 `.gitignore` 放行 `.ci-logs/`。

## [0.10.1] - 2026-12-31

- 优化 `.github/workflows/ci.yml` 的 `actions/setup-go` 配置：由精确锁定 `go-version-file: .dev-tools/go.mod` 改为向上兼容范围 `go-version: '^1.24.0'`，在云端构建机直接命中预装 Go 工具链，省去每次现场下载解压耗时。
- 扩充 `verify-build-cache` 占位核查清单（补充防临时目录分流导致云端缓存脱靶与预装工具链范围命中两项技术栈无关指引），并同步更新单测。

## [0.10.0] - 2026-12-31

- 将 `verify-testdata` 升级为第四颗「通用基线 + 高信息量模板提示」原子（复用 `toolutil.BaselineNoticeSpec`，支持 `--json` 结构化输出）：
  - 新增零写入只读快速模式 `--static`（核验造数注册表预设与主题完整性后输出造数工具日常推荐使用提示与业务主题接入/裁剪清单），注册为 `atom-verify-testdata-static` 并接入 `verify-static`，确保每次本地 `verify-fast` 均主动提醒造数工具的存在与推荐用法且不拖慢并行静检耗时；
  - 默认完整黑盒沙箱验收模式（`atom-verify-testdata`，保留在 `verify-instances-local`）在通过确定性/增量追加/路径守卫/安全清理/零污染核验后同步输出模板基线定制提示；
  - 清理 `cmd/eucli-testdata` 中一处冗余 `fs.Usage` 赋值，并补充 `verify-testdata` 静态目录、JSON 结构与负向校验单测。
- 更新根 `README.md`、`docs/testing.md`、`.dev-tools/README.md`、`cmd/eucli-testdata/README.md` 与 `cmd/verify-testdata/README.md`，显式声明造数工具的存在并明确推荐在日常开发、联调、压测与缺陷复现中优先使用。

## [0.9.0] - 2026-12-30

- 为 `common/actionrunner` 与 `cmd/run-actions` 新增**有界并发调度能力**（`--parallel` / `--max-jobs <N>`，默认上限取 `min(GOMAXPROCS, 4)`，完全向后兼容默认串行模式）：
  - 启动任何子进程前先全量预检动作存在性与调用栈环路；
  - 并发模式下为每颗动作独立缓冲标准输出与错误输出并在完成时原子刷屏，杜绝多路日志交错污染；
  - 任一动作返回非零退出码时立即取消共享上下文并终止全部兄弟子进程树，原样透传首个失败退出码并等待全部子进程彻底回收。
- 在 `eucli-run.json` 中为纯只读静态门禁组（`verify-static`）与纯打印占位引导组（`verify-placeholders`）默认启用 `--parallel`；同时明确保留大阶段门闩（`verify-static -> verify-unit -> verify-instances-local`）、独占算力基准（`verify-benchmark`）与工作区零污染快照实机验证的串行边界，并在 `docs/testing.md` 与 `cmd/run-actions/README.md` 补充并行与串行划界指引。

## [0.8.0] - 2026-12-26

- 将原先内嵌在 `verify-test-system` 中的两类技术栈有界静态检查拆离为两颗平级「通用基线 + 高信息量模板提示」独立原子（与 `verify-ssot` 同构，接入 `verify-static` 并消除未知技术栈静默跳过盲区）：
  - 新增 `verify-lint-baseline`（`atom-verify-lint-baseline`）：递归发现全仓 Rust（`Cargo.toml`，含多成员 Cargo workspace 继承防重复误报）、TypeScript（`tsconfig.json` 与对应 ESLint 配置）与 Python（`pyproject.toml`）严格 Lint 基线（`LINT-09`/`LINT-10`/`LINT-11`），修复原先仅查仓根的盲区，通过后输出按仓定制核查方向（支持 `--json`）。
  - 新增 `verify-timeout-baseline`（`atom-verify-timeout-baseline`）：移除根 `tsconfig.json` 前置门闩，全仓扫描非测试 Go 与 JS/TS 源码（含独立 `.mjs`/`.js`）中的一刀切硬编码超时字面量（`AP-01`），通过后输出跨语言超时拦截与活性管理核查方向（支持 `--json`）。
- 沉淀跨原子共享的源码扫描、目录过滤、路径解析与诊断排序原语至 `common/toolutil`；`verify-test-system` 回归纯技术栈无关的测试与治理体系元自检。

## [0.7.0] - 2026-12-26

- 升级 `common/toolutil/placeholder.go` 通用可运行引导机制（100% 向后兼容）：为 `PlaceholderSpec` / `PlaceholderReport` 新增可选 `Checklist` 编号核查清单；新增「通用基线 + 高信息量模板提示」公共原语 `BaselineNoticeSpec` / `BaselineNoticeReport` / `NormalizeBaselineNoticeSpec` / `NewBaselineNoticeReport` / `PrintBaselineNotice`。
- 新增跨栈单一事实源通用基线验证原子 `verify-ssot`（注册为 `atom-verify-ssot` 并接入 `verify-static`）：零预设跳过不存在文件，严格解析现存根清单版本号并拦截畸形清单与版本漂移，通过后打印五类单一事实源按仓核查方向（支持 `--json`）。
- 为 `verify-build-cache`、`verify-path-centralization`、`verify-visual-tokens` 三颗占位入口补充 3 项高信息量结构化 `Checklist`，其余 7 颗具体占位保持精简；同步更新根 `README.md`、`.dev-tools/README.md`、`.dev-tools/common/README.md` 与 `docs/testing.md`。

## [0.6.0] - 2026-12-26

- 新增两颗无技术栈预设的去硬编码可运行占位入口：`verify-path-centralization`（路径与文件名函数化归口，注册为 `atom-verify-path-centralization`）与 `verify-visual-tokens`（视觉色号与间距设计令牌化，注册为 `atom-verify-visual-tokens`），统一接入 `verify-placeholders` 与 `verify-instances-local` 并补齐根 `README.md` 与 `.dev-tools/README.md` 一跳索引。

## [0.5.0] - 2026-12-26

- `verify-test-system` 新增无技术栈预设的跨语言单文件行数上限门禁 `SIZE-01`（生产代码上限 `1000` 行、测试代码上限 `1500` 行，自动跳过自动生成文件、二进制资产、非代码文档/数据/锁文件与构建缓存目录），并按职责拆分本仓 `check_configs.go` / `check_workflows.go`。
- `verify-test-system` 新增 `CI-02` 门禁，拦截同时监听 `push` 与 `pull_request` 时 `push.branches` 包含功能分支或未限定受保护主干导致的重复触发；本仓 `.github/workflows/{ci.yml,doc-check.yml}` 同步收敛为仅主干 `push` + `pull_request` 触发。
- 新增无技术栈预设的可运行占位入口 `verify-build-cache`（注册为 `atom-verify-build-cache` 并接入 `verify-placeholders`），引导下游按本仓实际技术栈核对云端构建缓存配置与同仓互通；清理 `verify-data-migration` 中退役的阶段措辞。

## [0.4.0] - 2026-12-25

- 在 `common/toolutil` 新增纯标准库可复用占位执行辅助 `PlaceholderSpec` / `RunPlaceholder`（支持人类三行提示、`--json` 结构化输出、`--help` 及非法配置/参数快速失败）。
- 新增 7 颗按仓定制的可运行占位验证入口（`verify-functional`、`verify-service-auth`、`verify-data-migration`、`verify-extension-install`、`verify-subprocess-safety`、`verify-security-policy`、`verify-frontend-governance`），运行即输出适用条件、补全方向与不适用时的丢弃指引。
- 在 `eucli-run.json` 注册 7 项 `atom-verify-*` 动作与聚合动作 `verify-placeholders` 并接入 `verify-instances-local`（联动 `verify-all-local` 与云端 CI），同步补齐根 `README.md` 一跳索引与接入文档说明。

## [0.3.0] - 2026-12-25

- 新增跨语言性能基准与基线回归验收原子 `verify-benchmark`（注册为 `atom-verify-benchmark` 并接入 `verify-instances-local`），同步在 `common/localinst` 扩展 `BaselineSpec` / `CompareBaseline` / `LoadBaseline` / `SaveBaseline`，支持预热多轮中位数/P95 绝对阈值与基线 JSON 回归退化双重门禁。
- `verify-test-system` 新增 `AP-01` 静态反模式检查（基于 Go AST 拦截生产代码中 `http.Client.Timeout` / `context.WithTimeout` 及 TS/JS `AbortSignal.timeout` 的一刀切硬编码数字时长）与 `CI-01` 并发组门禁（防止同时监听 `push` 与 `pull_request` 且启用 `cancel-in-progress: true` 时互取消），并同步修复本仓 `.github/workflows/{ci.yml,doc-check.yml}` 并发组键。
- 修复 `common/localinst` Unix 进程树终止在父进程快速退出后偶发遗留孙进程的边界条件，补发进程组 `SIGKILL` 清扫。

## [0.2.0] - 2026-12-25

- `verify-test-system` 新增按需激活的多技术栈静态检查配置门禁：`LINT-09`（Rust `Cargo.toml` / `src-tauri/Cargo.toml` Clippy 基线）、`LINT-10`（TypeScript `tsconfig.json` 严格模式与 ESLint 关键规则保护）、`LINT-11`（Python `pyproject.toml` Ruff 基线），纯 Go 仓库自动跳过零误报。
- `verify-test-system` 复用同一同级隔离机制，将 `ISO-02` 扩展至仓根 `tools/` 与 `plugins/` 多子目录（覆盖 Go、JS/TS 与 Python 导入，允许自引及 `common/`、`shared/` 共享目录）。
- `verify-repro-build` 完整保留默认 Go 二进制模式，并新增 `--build-cmd` / `--output` / `--out-dir-env` / `--work-dir` 通用可复现构建模式，支持常规文件及 `.zip` / `.tar.gz` 归档的流式 SHA-256 与逐项内容/元数据/顺序差异定位。

## [0.1.0] - 2026-12-25

- 初始化单语言纯标准库 Go 跨栈测试与代码治理底座（`.dev-tools/` 六大公共支撑包 + 十颗独立工具/验证原子 + 双平台云端 CI 模板）。
- 内置测试体系合规元自检（`verify-test-system`），含导入隔离、配置门禁、文档一跳、洁净度与 `TPL-01` 模板版本印记强校验。
- 接入根层 `eucli-templates.json` 与 `CHANGELOG.md`，对齐上游 `eucli-repo-base@0.1.0`。
