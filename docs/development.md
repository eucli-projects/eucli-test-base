> 归属：[文档总索引](./README.md)

# 地基结构与叠加约定

本模板延续通用源码仓库地基的无冲突分区设计，所有测试与治理工具物理隔离在 `.dev-tools/`，不侵占产品源码空间。

## 分区职责

| 路径 | 职责边界 |
| --- | --- |
| `README.md` | 仓库唯一总入口：写清定位、职责边界、场景速查，以及一跳直达全仓有效文档的总目录 |
| `docs/` | 对外专题文档区：存放随源码公开的定稿说明，入口统一为大写 `README.md` |
| `.dev-tools/` | 仓库级开发与治理工具物理隔离区：独立 Go 模块（零第三方依赖），禁止产品源码导入 |
| `.github/workflows/` | 云端自动化工作流区：`doc-check.yml` 负责纯文档秒级门禁，`ci.yml` 负责全量双平台验证且忽略纯 `.md` 改动 |
| `eucli-run.json` | 仓库统一动作编排入口：收口底层 `atom-*` 原子与上层 `verify-*` 薄封装 |
| `eucli-templates.json` | 模板版本印记清单：模板仓声明自身三段式版本，下游仓记录所对齐的上游模板名与版本号 |
| `CHANGELOG.md` | 模板三段式版本变更日志：记录每次 `vX.Y.Z` 发版改动，便于下游按差量对齐 |
| `.gitattributes` / `.gitignore` | 跨平台换行策略（默认 LF，Windows 脚本锁定 CRLF）与分层忽略基线 |
| `.gitleaks.toml` | 静态密钥扫描最小基线：继承官方默认规则集，永不整目录豁免测试代码 |

## 三层叠加约定

推荐按「通用地基 -> 测试与治理底座 -> 应用形态模板」依次叠加：

1. **目录天然隔离**：
   - `.dev-tools/` 与 `.github/workflows/ci.yml` 归本测试底座所有；
   - 产品源码目录（如 `cmd/`、`internal/`、`src/` 等）与对应语言配置归应用形态模板所有；
   - 需逐字节校验指纹的资产目录，在该子目录内单独放置局部 `.gitattributes`（写入 `* -text`）。
2. **四处根层聚合文件按段扩展**：
   - `README.md`：替换为目标项目定位，并在完整总目录补齐新文档与工具的一跳链接；
   - `eucli-run.json`：保留底座原子与薄封装骨架，向 `verify-static` / `verify-unit` / `verify-instances-local` 追加业务语言动作；
   - `eucli-templates.json`：下游仓移除 `self` 并在 `templates` 中记录所叠加的各上游模板名与三段式版本号（由 `verify-test-system` 自动核验格式与存在性）；上层模板仓同时维护 `self` 与 `CHANGELOG.md`；
   - `.gitignore`：在对应分段下方追加目标技术栈的构建与依赖忽略规则（如有新增非源码大目录，同步在 `.gitleaks.toml` 最小白名单中排除并写明注释）。
