> 归属：[文档总索引](./README.md)

# 测试与治理底座接入指南

`eucli-test-base` 采用**单语言纯标准库 Go 统一骨架 + 命令行插槽呼叫各语言工具**的架构：全生态只维护一套零依赖底座，各技术栈只需通过 `eucli-run.json` 挂载各自的编译、Lint、单测与实机动作。

## 分层逻辑架构

1. **零污染支撑层（`.dev-tools/common/`）**：提供自隔离会话、按环境变量拆分的哨兵主目录、多端口同时预占、跨平台整棵进程树终止（含孙进程回收）、受控输出截断与行级限流、活动看门狗超时、工作区与禁止目录前后快照比对、预热多轮与基线回归性能辅助，以及可插拔测试数据生成引擎。
2. **单主题原子层（`.dev-tools/cmd/verify-*`）**：每颗验证原子都是独立的 `package main`，支持单独直调并自带隔离临时目录的负向反证单测；涵盖文档体检、密钥扫描、静态 Lint、四颗「通用基线 + 高信息量模板提示」原子（`verify-ssot`、`verify-lint-baseline`、`verify-timeout-baseline`、`verify-testdata`）、测试体系元自检、隔离探针、可复现构建与性能基准；同级原子禁止互相导入，公共能力全部收口在 `common/`。其中针对因仓/因技术栈而异的主题，底座提供两档可运行引导形态：可抽出零误报基础检查的主题（如 `verify-ssot`、`verify-lint-baseline`、`verify-timeout-baseline`、`verify-testdata`）采用「通用基线 + 高信息量模板提示」，先拦截真问题并在通过后输出定制清单；纯业务/栈相关主题提供按仓定制占位入口（经 `verify-placeholders` 接入 `verify-instances-local`），输出适用条件、核查方向与丢弃指引并退出 0，方便下游就地定制摘牌或直接删除。
3. **薄壳编排与路由层（`eucli-run.json` + `run-actions` + `ci-route` + `ci-logs`）**：`run-actions` 跨平台调度动作，带循环调用栈保护，并支持通过 `--parallel` / `--max-jobs` 开启有界并发（独立缓冲输出不串花、任一失败立即终止兄弟子进程树）。并行与串行划界遵循资源独占原则：**只读静态门禁组（`verify-static`）、纯打印占位组（`verify-placeholders`）以及多技术栈下游仓中互不争锁的跨栈单测组（`verify-unit`）推荐启用 `--parallel`**；宏观阶段顺序（`verify-static -> verify-unit -> verify-instances-local`）、同工具链共享编译锁的任务、需要独占算力的性能基准（`verify-benchmark`）及全工作区零污染快照实机验收保持串行。轻检（`verify-static` / `verify-unit` / `verify-fast`）本机秒跑，重检（`verify-instances` / `verify-all`）默认经 `ci-route` 路由至双平台云端 CI（跑完自动顺手归档当次日志）并保留 `*-local` 离线兜底；另配 `ci-logs`（动作 `ci-logs-sync`）可随时增量拉回最近 100 次云端测试与发版完整日志、步骤耗时与汇总索引（普通单仓落主仓 `.ci-logs/`，多分支开发空间落外层 `runtime/ci-logs/`，首次写入自动落盘局部 `.gitignore` 且全套静态门禁自动跳过）。

## 各语言插槽接入方式

将本底座叠加到具体技术栈仓库后，无需重写 `.dev-tools/`，只需按需挂载 3 类插槽：

| 插槽 | 接入位置 | 典型挂载示例 |
| --- | --- | --- |
| **静态检查插槽** | `eucli-run.json` → `verify-static` | 追加 TS `tsc` / ESLint、Rust `clippy`、Python `ruff` 或自定义静态规则原子 |
| **代码内测插槽** | `eucli-run.json` → `verify-unit` | 追加业务 Go/TS/Rust/Python 单元测试与固定种子属性/模糊测试动作 |
| **实机与造数插槽** | `.dev-tools/cmd/eucli-testdata` & `verify-instances-local` | 注册本项目业务造数主题与冻结历史/故障样本，挂载业务实机/界面验收原子 |

## 测试数据生成器（强烈推荐日常开发与排障使用）

本底座开箱内置纯标准库 Go 造数生成器（`.dev-tools/cmd/eucli-testdata`，动作入口 `testdata-list`）与配套验证原子（`verify-testdata`）。**对于一切有状态项目，强烈推荐在日常新功能开发、界面联调、性能压测、自动化测试与 Bug 复现时优先使用造数工具**，直接向显式 `--out <外部目录>` 一键生成确定性、可复现、可防重增量追加且可安全清理的干净数据环境，彻底告别手搓脏数据或向源码树提交大体积成品数据库夹具。

- **业务接入方式**：在 `.dev-tools/common/testdatagen`（或本仓业务语言侧）按「必备基底 + 业务域主题原子 + 场景预设 + 冻结故障样本」注册真实业务数据，常规当前态原子优先调用仓内权威写盘契约，旧版迁移与坏数据原子保持独立冻结。
- **运行期提醒与摘牌/裁剪闭环**：模板底座默认将 `atom-verify-testdata-static`（`verify-testdata --static`，只读目录校验 + 模板基线提示）挂入 `verify-static`（随每次 `verify-fast` 并行触发），同时在 `verify-instances-local` 保留完整黑盒沙箱验收 `atom-verify-testdata`；只要下游尚未接入本仓真实业务主题，每次本地快检与全量验收都会主动提醒造数工具的存在与推荐用法。接入本仓业务定型后移除模板提示并保留持续门禁；纯无状态库/纯脚本仓可按提示整体裁剪。

## 元自检门禁（`verify-test-system`）

`verify-test-system` 将测试与治理体系本身的硬性规范直接固化为确定性检查，覆盖五大维度：

- **导入与目录隔离**：产品源码禁引 `.dev-tools/`、`.dev-tools/` 及仓根 `tools/`/`plugins/` 同级子目录禁互引（放行自身与 `common/`/`shared/`）、`.dev-tools/` 禁引宿主 `internal/`、`run-actions` 禁直引验证原子包、`verify-*` 须为独立可执行入口；
- **配置与门禁基线**：`.golangci.yml` v2 全量 14 项基线规则 + `forbidigo`（禁裸 `time.Sleep`）+ `depguard` + 测试豁免红线；`.gitleaks.toml` 官方规则继承、注释白名单与严禁整目录排除测试；`.gitattributes` 跨平台换行与指纹目录锁；`eucli-templates.json` 模板版本印记与严格三段式语义化版本（模板仓同步校验 `CHANGELOG.md` 标题与 `version.json` 一致性）；（多栈 Rust/TS/Python 严格 Lint 配置基线 `LINT-09/10/11` 由平级基线原子 `verify-lint-baseline` 负责递归扫描与定制引导）；
- **原子与负向反证存在性**：每颗 `verify-*` 必带 `*_test.go`，文档体检与密钥扫描原子强制带隔离临时目录负向反证与 `--redact` 脱敏，`eucli-run.json` 含标准分层与 `ci-route` 路由；
- **文档健康与轻重 CI 分离**：零空壳目录、根 `README.md` 严格一跳直达、命名与相对路径纪律、零越界引用、零 AI 污染文件、文档门禁全历史检出、重型 CI 忽略纯 `.md` 改动，以及 `CI-01` 并发组区分 `github.event_name`（防 `push` / `pull_request` 互取消）、`CI-02` 禁止功能分支双触发；
- **洁净度、单文件上限与确定性**：零宿主机绝对路径硬编码、零已提交数据库/大体积二进制测试夹具、造数确定性原子禁裸时钟与网络、`.dev-tools/` 禁裸魔法数超时、跨语言单文件行数上限 `SIZE-01`，以及零无理由 `//nolint` 与 `gitleaks:allow`（跨栈一刀切硬编码超时 `AP-01` 由平级基线原子 `verify-timeout-baseline` 负责全仓扫描与定制引导）。

## 人工复核清单（非机械项）

以下软性工程判断无法由静态规则替代，须在评审与发版前人工核对：

- 业务测试主题粒度与风险覆盖是否匹配真实业务边界；
- 性能基准阈值选取与高危属性不变量设计是否有效；
- 文档措辞是否简洁、无复述代码且依赖锚点保持克制（刷新锚点分支合并时须使用普通合并，禁止 squash/rebase）；
- 通用软件交付前的全新空白目录首次运行陌生人视角实机复核；
- 若历史上确认泄露过真实凭据，须立即吊销轮换并清理提交历史。
