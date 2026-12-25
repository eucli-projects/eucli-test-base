# Changelog

本仓库遵循三段式语义化版本规范（`MAJOR.MINOR.PATCH`），每次发版同步打对应 `vX.Y.Z` Git 标签并在本文件记录面向下游的变更摘要。

## [0.3.0] - 2026-12-25

- 新增三颗纯标准库 Go 独立验证原子并接入 `eucli-run.json`：`verify-stranger-check`（`atom-stranger-check`，陌生人视角复核宿主机盘符/用户主目录/UNC/私网 IP 与自定义禁用词，接入 `verify-static`）、`verify-benchmark`（`atom-verify-benchmark`，扩展 `localinst.BaselineSpec` / `CompareBaseline` 实现预热多轮绝对阈值与基线回归双门禁，接入 `verify-instances-local`）、`verify-subprocess`（`atom-verify-subprocess`，跨平台实机验收输出截断、高频行级限流与取消后孙进程树彻底清零及端口/锁释放，接入 `verify-instances-local`）。
- `verify-test-system` 新增 `AP-01` 静态反模式检查（基于 Go AST 拦截生产代码中 `http.Client.Timeout` / `context.WithTimeout` 及 TS/JS `AbortSignal.timeout` 的一刀切硬编码数字时长）与 `CI-01` 并发组门禁（防止同时监听 `push` 与 `pull_request` 且启用 `cancel-in-progress: true` 时互取消），并同步修复本仓 `.github/workflows/{ci.yml,doc-check.yml}` 并发组键。
- 新增零依赖可复用契约验证套件 `.dev-tools/common/contractkit`，一次性覆盖缓存原地修改与失效依据校验、刷新归属与静默空转检查、单项故障爆炸半径隔离、数据迁移原子回滚与备份篡改拦截、扩展冷装/升级/活动任务拦截与四类破包验证，以及双向 + fail-closed 安全策略判定验证（全套内置正向与负向反证单测）。

## [0.2.0] - 2026-12-25

- `verify-test-system` 新增按需激活的多技术栈静态检查配置门禁：`LINT-09`（Rust `Cargo.toml` / `src-tauri/Cargo.toml` Clippy 基线）、`LINT-10`（TypeScript `tsconfig.json` 严格模式与 ESLint 关键规则保护）、`LINT-11`（Python `pyproject.toml` Ruff 基线），纯 Go 仓库自动跳过零误报。
- `verify-test-system` 复用同一同级隔离机制，将 `ISO-02` 扩展至仓根 `tools/` 与 `plugins/` 多子目录（覆盖 Go、JS/TS 与 Python 导入，允许自引及 `common/`、`shared/` 共享目录）。
- `verify-repro-build` 完整保留默认 Go 二进制模式，并新增 `--build-cmd` / `--output` / `--out-dir-env` / `--work-dir` 通用可复现构建模式，支持常规文件及 `.zip` / `.tar.gz` 归档的流式 SHA-256 与逐项内容/元数据/顺序差异定位。

## [0.1.0] - 2026-12-25

- 初始化单语言纯标准库 Go 跨栈测试与代码治理底座（`.dev-tools/` 六大公共支撑包 + 十颗独立工具/验证原子 + 双平台云端 CI 模板）。
- 内置测试体系合规元自检（`verify-test-system`），含导入隔离、配置门禁、文档一跳、洁净度与 `TPL-01` 模板版本印记强校验。
- 接入根层 `eucli-templates.json` 与 `CHANGELOG.md`，对齐上游 `eucli-repo-base@0.1.0`。
