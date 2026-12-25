# Changelog

本仓库遵循三段式语义化版本规范（`MAJOR.MINOR.PATCH`），每次发版同步打对应 `vX.Y.Z` Git 标签并在本文件记录面向下游的变更摘要。

## [0.1.0] - 2026-12-25

- 初始化单语言纯标准库 Go 跨栈测试与代码治理底座（`.dev-tools/` 六大公共支撑包 + 十颗独立工具/验证原子 + 双平台云端 CI 模板）。
- 内置测试体系合规元自检（`verify-test-system`），含导入隔离、配置门禁、文档一跳、洁净度与 `TPL-01` 模板版本印记强校验。
- 接入根层 `eucli-templates.json` 与 `CHANGELOG.md`，对齐上游 `eucli-repo-base@0.1.0`。
