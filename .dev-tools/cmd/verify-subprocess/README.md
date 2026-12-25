> 归属：[开发工具总索引](../../README.md)

# `verify-subprocess`：子进程限流与进程树安全终止验收原子

零外部依赖的跨平台实机验证原子，通过自拉起内部受控辅助工作进程，端到端验证 `common/localinst` 的三项子进程保护契约与零污染不变量。

## 三大验收场景

1. **输出量受控截断（`output-volume-truncation`）**：子进程持续输出超出上限数倍的流量，断言 `BoundedBuffer` 严格控容并附带截断标记，无 OOM 或管道卡死；
2. **高频行级限流（`line-rate-cap`）**：子进程突发输出数千条微行事件，断言 `LineRateLimiter` 完整排空管道防阻塞且严格执行速率/总量上限；
3. **进程树级联终止（`process-tree-cascading-termination`）**：父进程拉起持有真实 TCP 监听端口与独占锁文件的顽固孙进程，取消父上下文后断言父孙进程全数终止、TCP 端口可立即重新绑定、锁文件句柄完全释放且源码树与哨兵目录零污染。

## 调用方式

完整参数见 `go -C .dev-tools run ./cmd/verify-subprocess --help`；支持 `--json` 结构化输出。
