# eucli-test-base

面向 `eucli` 系列的单语言（纯标准库 Go、零第三方依赖）跨栈测试与代码治理底座模板，直接叠加在通用源码仓库地基之上。

**职责边界**
- 负责：提供与产品源码物理隔离的 `.dev-tools/` 验证与治理底座、自隔离沙箱运行支撑、测试数据即代码生成器骨架、跨平台动作编排、重型验证默认云端 CI 路由，以及专门校验测试体系自身是否合规的元自检原子。
- 不负责：承载具体业务源码或强绑定单一应用形态；各语言专属的代码内部单测、属性测试与 Linter 配置由上层应用形态模板通过 `eucli-run.json` 插槽挂载接入。

## 场景速查

- **快速本地自检**：执行 `go -C .dev-tools run ./cmd/run-actions --root .. verify-fast`（覆盖静态门禁、元自检与底座单测）。
- **离线全量验收**：执行 `go -C .dev-tools run ./cmd/run-actions --root .. verify-all-local`（或由 `verify-all` 经 `ci-route` 自动接管/触发云端 CI 并在结束后自动归档当次运行日志）。
- **同步云端日志档案（复盘慢点与故障）**：执行 `go -C .dev-tools run ./cmd/ci-logs --root ..`（或动作 `ci-logs-sync`），增量拉取最近 100 次云端测试与发版完整日志及耗时索引（单仓落主仓 `.ci-logs/`，多分支开发空间落外层 `runtime/ci-logs/`，自带局部 `.gitignore` 绝不入库）。
- **造隔离测试数据（强烈推荐日常开发与排障使用）**：本底座内置纯 Go 零依赖造数生成器，开发新功能、UI 联调、压测与复现 Bug 时优先使用它生成干净隔离数据（告别手搓脏数据）；执行 `go -C .dev-tools run ./cmd/eucli-testdata list` 查看预设与主题，再以 `--out <外部目录>` 注入。
- **叠加到新仓库**：先拉取通用源码仓地基，再叠加本模板的 `.dev-tools/`、`.github/workflows/ci.yml` 与 `docs/testing.md`，并按 [测试与治理底座接入指南](docs/testing.md) 接入各语言检查插槽。

## 完整总目录

### 一、专题文档（[文档总索引](docs/README.md)）

| 章节 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [地基结构与叠加约定](docs/development.md) | 说明仓库基础目录职责、模板版本印记约定、基础自检与上层模板无冲突合并契约 | 新建仓库、排查四处根层聚合文件合并规则或对齐上游模板版本时 |
| [测试与治理底座接入指南](docs/testing.md) | 说明纯 Go 单语言底座的分层架构、语言插槽接法、元自检规则清单与双平台云端 CI | 接入本底座、挂载 Go/TS/Rust/Python 检查插槽或排查元自检红灯时 |
| [版本变更记录](CHANGELOG.md) | 按三段式语义化版本记录本底座模板历次改动摘要 | 下游仓库比对上游版本并按差量对齐升级时 |

### 二、底座支撑与编排工具（[开发工具总索引](.dev-tools/README.md)）

| 模块 / 工具 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [共享支撑底座 (`common/`)](.dev-tools/common/README.md) | 零依赖公共支撑：自隔离会话、进程树回收、哨兵目录、零污染守卫、造数引擎、CI 路由与预览原语 | 扩展新验证原子、接入业务造数主题或编写隔离实机工具时 |
| [跨平台动作执行器 (`run-actions`)](.dev-tools/cmd/run-actions/README.md) | 读取 `eucli-run.json` 顺序或有界并行编排薄封装动作，防循环依赖并跨平台透传退出码 | 维护组合验证入口或排查动作调度时 |
| [云端 CI 路由器 (`ci-route`)](.dev-tools/cmd/ci-route/README.md) | 将 `verify-all` / `verify-instances` 默认路由到 GitHub Actions 云端 CI（跑完自动归档日志）并保留 `*-local` 兜底 | 调整云端验证路由、排查未推送拦截或离线兜底时 |
| [云端日志滚动档案 (`ci-logs`)](.dev-tools/cmd/ci-logs/README.md) | 增量拉取最近 100 次云端测试与发版完整日志、作业耗时与汇总索引，自适应单仓/多分支空间落点并自带局部忽略 | 定期复盘云端耗时瓶颈、偶发抖动与历史失败根因时 |
| [测试数据生成器 (`eucli-testdata`)](.dev-tools/cmd/eucli-testdata/README.md) | **推荐日常开发与排障首选**：测试数据即代码（必备基底 + 主题原子 + 预设 + 冻结故障样本），外部目录注入与安全回收 | 日常开发、联调、压测、复现缺陷生成隔离数据或扩展业务主题时 |

### 三、独立验证原子（均可独立直调且自带负向反证）

| 验证原子 | 干嘛的 | 覆盖边界 |
| --- | --- | --- |
| [静态文档体检 (`verify-doc-check`)](.dev-tools/cmd/verify-doc-check/README.md) | 封装无状态 `edm` 执行严格文档与一跳直达门禁 | 死链、野文档、一跳深度超限、依赖锚点与临时目录双项负向反证 |
| [静态密钥扫描 (`verify-secret-scan`)](.dev-tools/cmd/verify-secret-scan/README.md) | 封装 `gitleaks` 执行工作区/暂存区/全量历史脱敏扫描 | `.gitleaks.toml` 官方规则继承校验与运行时合成陷阱负向反证 |
| [静态代码检查 (`verify-static-lint`)](.dev-tools/cmd/verify-static-lint/README.md) | 统一执行 `gofmt`、`go vet` 与 `golangci-lint`（含配置核验与串行锁保护） | `.dev-tools` 及仓内 Go 模块的编译/类型/广义 Lint 规则门禁 |
| [单一事实源基线 (`verify-ssot`)](.dev-tools/cmd/verify-ssot/README.md) | 通用基线 + 模板提示：自动核对现存根清单版本一致性并输出五类单一事实源按仓核查方向 | 多清单版本漂移/畸形清单拦截、按需跳过缺失清单与 `template_baseline` 定制引导 |
| [多栈 Lint 配置基线 (`verify-lint-baseline`)](.dev-tools/cmd/verify-lint-baseline/README.md) | 通用基线 + 模板提示：递归扫描并核对现存 Rust/TS/Python 严格 Lint 配置基线（`LINT-09/10/11`）并输出多栈扩展清单 | 嵌套子项目与 Cargo workspace 继承覆盖、无对应栈自动跳过与 `template_baseline` 定制引导 |
| [硬编码超时反模式基线 (`verify-timeout-baseline`)](.dev-tools/cmd/verify-timeout-baseline/README.md) | 通用基线 + 模板提示：无 `tsconfig.json` 前置地全仓扫描非测试 Go 与 JS/TS 裸写硬编码超时（`AP-01`）并输出定制清单 | Go `http.Client.Timeout` / `context.WithTimeout`、JS/TS `AbortSignal.timeout` 拦截与 `template_baseline` 定制引导 |
| [测试体系元自检 (`verify-test-system`)](.dev-tools/cmd/verify-test-system/README.md) | 校验仓库测试与治理体系自身是否遵守全部技术栈无关硬性规范 | 导入与同级隔离、原子独立性、`.golangci.yml`/密钥/Git/CI 并发与防重触发 (`CI-01`/`CI-02`)、单文件行数上限 (`SIZE-01`)、文档树与洁净度 |
| [隔离与进程树自检 (`verify-isolation`)](.dev-tools/cmd/verify-isolation/README.md) | 以真实独立探针二进制验证多实例隔离与零污染契约 | 并发端口/数据隔离、锁与端口冲突拒绝、参数优先级、孙进程清零与零污染 |
| [测试数据基线与端到端验收 (`verify-testdata`)](.dev-tools/cmd/verify-testdata/README.md) | 通用基线 + 模板提示：校验 `eucli-testdata` 目录与全生命周期确定性契约，并提醒日常推荐用法及按仓接入业务主题 | `--static` 快速目录核验与模板提示接入 `verify-static`，全套确定性/防重追加/路径守卫/安全回收与零污染黑盒验收接入 `verify-instances-local` |
| [可复现构建验收 (`verify-repro-build`)](.dev-tools/cmd/verify-repro-build/README.md) | 双独立临时目录与独立缓存下核验产物逐字节一致 | Go 静态可复现编译、通用命令文件与 `.zip`/`.tar.gz` 归档逐项差异定位及工作区零污染 |
| [性能基准验收 (`verify-benchmark`)](.dev-tools/cmd/verify-benchmark/README.md) | 预热加多轮采样的中位数/P95 性能门禁原子 | 内置自基准与外部命令基准、绝对阈值与基线 JSON 回归退化双重门禁 |

### 四、按仓定制占位入口（运行即提示补全或删除）

| 占位入口 | 对应场景 | 处理方式 |
| --- | --- | --- |
| [功能正确性 (`verify-functional`)](.dev-tools/cmd/verify-functional/README.md) | 业务逻辑契约、异常分支、历史回归与属性/模糊测试 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [服务启动与鉴权 (`verify-service-auth`)](.dev-tools/cmd/verify-service-auth/README.md) | 常驻服务端或本地 HTTP/IPC 冷启动与鉴权隔离 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [数据迁移与恢复 (`verify-data-migration`)](.dev-tools/cmd/verify-data-migration/README.md) | 本地持久化跨版本升级、旧版兼容、回滚与局部损坏防护 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [扩展安装与破包拦截 (`verify-extension-install`)](.dev-tools/cmd/verify-extension-install/README.md) | 插件或工具包动态安装、更新、防覆盖与破包拒装 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [子进程安全与进程树 (`verify-subprocess-safety`)](.dev-tools/cmd/verify-subprocess-safety/README.md) | 业务派生外部子进程的限流、防洪与整棵进程树清理 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [安全策略判定 (`verify-security-policy`)](.dev-tools/cmd/verify-security-policy/README.md) | 命令安全分析、路径穿越守卫、输入清洗与权限过滤 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [前端治理与状态刷新 (`verify-frontend-governance`)](.dev-tools/cmd/verify-frontend-governance/README.md) | React/前端 UI 或桌面宿主+渲染双层治理与刷新防回归 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [云端构建缓存互通 (`verify-build-cache`)](.dev-tools/cmd/verify-build-cache/README.md) | 按本仓实际技术栈核对日常 CI 与发版流的依赖/编译缓存互通 | 运行查看指引；适用时就地落实，不适用直接删除 |
| [路径与文件名函数化归口 (`verify-path-centralization`)](.dev-tools/cmd/verify-path-centralization/README.md) | 业务配置、数据、缓存、日志等路径与文件名收敛到入口函数派生（去硬拼接） | 运行查看指引；适用时就地替换，不适用直接删除 |
| [视觉色号与间距设计令牌化 (`verify-visual-tokens`)](.dev-tools/cmd/verify-visual-tokens/README.md) | 图形界面、前端样式或主题系统中拦截裸写色号与固定间距字面量（去硬编码） | 运行查看指引；适用时就地替换，纯后端/CLI 仓直接删除 |
