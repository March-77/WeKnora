# Sandbox Studio 部署与运维

## 前置条件

- 已按 [沙箱集群与标准模板](../sandbox-cluster.md) 配置 CubeSandbox 或 E2B；Studio 不支持 Local/Docker。
- 模板使用本版本 `docker/Dockerfile.sandbox`，包含非 root `user`、envd、Python 3.11、Pillow 11.3.0 与 python-pptx 1.0.2。
- `/workspace/output` 可由 `user` 写入；provider 模板设置 CPU、内存、磁盘和最大生命周期硬限制。
- 反向代理必须允许 `/api/v1/sandbox-studio/ws` Upgrade；仓库 `frontend/nginx.conf` 已提供专用 location，Vite 开发代理已启用 WS。

## 租户配置

空间管理员在“设置 → 沙箱后端”中编辑 Cube/E2B 配置并打开 Sandbox Studio。示例 JSON 字段：

```json
{
  "studio": {
    "enabled": true,
    "max_concurrent_terminals": 2,
    "idle_timeout_sec": 600,
    "max_runtime_sec": 3600,
    "max_file_size_bytes": 52428800,
    "max_total_bytes": 209715200,
    "max_files": 200,
    "output_ring_bytes": 1048576,
    "max_cpu_time_millis": 1800000,
    "max_memory_bytes": 2147483648,
    "max_disk_bytes": 209715200,
    "allowed_extensions": [".pptx", ".xlsx", ".html", ".json", ".csv", ".txt", ".md", ".png", ".jpg", ".jpeg", ".webp", ".pdf"]
  }
}
```

零值会采用有限默认值；负值和超出服务端防御上限的值会被拒绝。`max_total_bytes` 不得大于 `max_disk_bytes`，idle 不得大于 max runtime。

## 代理与扩缩容

WebSocket 路由需要 HTTP/1.1 Upgrade、长连接超时和不缓冲。浏览器 URL 由应用 base path 推导，因此 LocalHub 子路径部署不能硬编码站点根。

Redis 共享现有 session→sandbox binding。live PTY handle、一次性 ticket、replay ring 仍是进程内状态，因此：

- 推荐 Studio 服务单副本；或
- 负载均衡以登录会话/客户端做粘性路由，使 ticket POST、WS upgrade 和重连落到同一实例；
- 发布前先排空终端连接。滚动重启会丢失内存 replay，但远端 provider PTY 在租约内仍可由同实例状态存在时 attach；无状态跨实例恢复不在本版范围。

## 资源与审计

硬限制必须在 Cube/E2B 模板或控制面配置；应用 watchdog 每 2 秒采样 `/proc`/`ps` 与 output `du`，落实更紧的租户限制。达到 idle/runtime/CPU/memory/disk 任一阈值后先 SIGTERM，等待配置的 grace，再 SIGKILL。

监控至少包括终端打开数、断线重连、replay truncation、超限 reason、资源峰值、provider 错误率、P50/P95 首字节延迟和孤儿 sandbox。审计只保存命令摘要、路径、时长、退出码、backend、reason、peak usage，不保存 stdout/stderr；密钥形态在落库前脱敏。

## 上线检查

- Cube/E2B 分别运行同一 PTY conformance；
- 两后端分别运行 30 次以上 benchmark 并保留原始 JSON；
- HTML 四项隔离探针通过；
- traversal、双编码与 symlink escape 测试通过；
- 压测触发 CPU/memory/disk/idle/runtime 并核对 UI exit reason 与审计一致；
- 发布、扩容、排空、模板回滚和孤儿清理均经过演练。
