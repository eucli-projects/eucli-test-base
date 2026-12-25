# Changelog

本仓库遵循三段式语义化版本规范（`MAJOR.MINOR.PATCH`），每次发版同步打对应 `vX.Y.Z` Git 标签并在本文件记录面向下游的变更摘要。

## [0.2.0] - 2026-12-25

- `verify-test-system` 新增按需激活的多技术栈静态检查配置门禁：`LINT-09`（Rust `Cargo.toml` / `src-tauri/Cargo.toml` Clippy 基线）、`LINT-10`（TypeScript `tsconfig.json` 严格模式与 ESLint 关键规则保护）、`LINT-11`（Python `pyproject.toml` Ruff 基线），纯 Go 仓库自动跳过零误报。
- `verify-test-system` 复用同一同级隔离机制，将 `ISO-02` 扩展至仓根 `tools/` 与 `plugins/` 多子目录（覆盖 Go、JS/TS 与 Python 导入，允许自引及 `common/`、`shared/` 共享目录）。
- `verify-repro-build` 完整保留默认 Go 二进制模式，并新增 `--build-cmd` / `--output` / `--out-dir-env` / `--work-dir` 通用可复现构建模式，支持常规文件及 `.zip` / `.tar.gz` 归档的流式 SHA-256 与逐项内容/元数据/顺序差异定位。

## [0.1.0] - 2026-12-25

- 初始化单语言纯标准库 Go 跨栈测试与代码治理底座（`.dev-tools/` 六大公共支撑包 + 十颗独立工具/验证原子 + 双平台云端 CI 模板）。
- 内置测试体系合规元自检（`verify-test-system`），含导入隔离、配置门禁、文档一跳、洁净度与 `TPL-01` 模板版本印记强校验。
- 接入根层 `eucli-templates.json` 与 `CHANGELOG.md`，对齐上游 `eucli-repo-base@0.1.0`。
