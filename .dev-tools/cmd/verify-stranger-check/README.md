> 归属：[开发工具总索引](../../README.md)

# `verify-stranger-check`：陌生人视角复核验收原子

面向公开源码仓库与通用软件交付的纯标准库 Go 静态复核原子，自动排查隐藏在本机环境中的私有路径、内网地址与作者私有上下文残留。

## 检查范围与规则

扫描全仓非测试文本文件（涵盖生产源码、配置、清单、脚本与全部 Markdown 文档；自动跳过 `.git`、构建缓存目录、二进制文件及测试夹具文件），执行四类确定性规则：

- `STRANGER-01`：拦截硬编码 Windows 盘符绝对路径（改用相对路径、`<工作目录>` 或 `%APPDATA%` 等中性占位符）；
- `STRANGER-02`：拦截硬编码 Unix 用户主目录路径（改用 `~/.config` 或 `/home/<user>` 等占位符）及 UNC 网络共享路径；
- `STRANGER-03`：拦截默认配置、源码与文档中的硬编码私网 RFC1918 IPv4 地址（回环地址 `127.0.0.1` / `localhost` 合法放行）；
- `STRANGER-04`：拦截调用方通过 `--forbid-token`（可重复）或 `--forbid-file` 指定的仓库私有上下文标记。

## 调用方式

完整参数见 `go -C .dev-tools run ./cmd/verify-stranger-check --help`；支持 `--json` 结构化输出。
