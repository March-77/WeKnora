# Sandbox Studio API 与 WebSocket 协议

所有 REST 路由位于 `/api/v1/sandbox-studio/sessions/:id`，需要 Viewer 以上权限及严格会话所有权；Chat API Key 可访问。响应沿用 `{ "success": true, "data": ... }`。

## REST

| 方法 | 路径 | 请求/用途 |
| --- | --- | --- |
| GET | `/capabilities?sandbox_config_id=` | 可用 Cube/E2B、默认配置、preview kinds、output root 与全部限制 |
| POST | `/tickets` | JSON `{sandbox_config_id?, terminal_id?}`；签发 30 秒一次性 WS ticket |
| GET | `/files?path=.` | 递归/目录文件项及 `files/bytes` 使用量 |
| GET | `/files/content?path=` | 鉴权读取；统一 attachment、`private, no-store`、deny CSP、`nosniff`；SPA 仅经 Blob/srcdoc 预览 |
| POST | `/files/upload` | multipart `file`，可选目录字段 `path` |
| PATCH | `/files` | JSON `{path,new_path}` 原子 rename |
| DELETE | `/files?path=` | 删除文件或目录 |
| POST | `/directories` | JSON `{path}` |
| GET | `/artifacts` | 稳定 artifact ID、MIME、SHA-256、renderer、entrypoint 与缩略图 |
| GET | `/audit?cursor=&limit=&action=&outcome=` | session scope 游标分页 |

路径是相对 `/workspace/output` 的逻辑路径。服务端可接受 URL 编码，但会反复解码到稳定值并拒绝绝对路径、NUL、控制字符、空段和任何 traversal；客户端的 path helper 只是体验优化，不是安全边界。

常见状态：400 无效路径/帧/配额，403 ticket 无效、已使用、过期或 Origin 不符，404 session/terminal 不存在或不属于调用者，429 并发终端达到限制，503 后端或 Studio 不可用。

## WebSocket 建连

1. 带正常 REST 鉴权和浏览器 `Origin` 请求 `POST /tickets`。
2. 连接返回的 `/api/v1/sandbox-studio/ws?ticket=<opaque>`；不要把 JWT/API Key 放进 URL。
3. 15 秒内发送第一帧 `open` 或 `attach`。ticket 在升级前即被消费，失败后必须重新签发。

客户端帧公共字段为 `type`、可选 `session_id`、`terminal_id`；`tenant_id` 即使提供也只用于与服务端身份比对，不能改变租户。

```json
{"type":"open","session_id":"...","cols":120,"rows":32,"last_seq":0,"last_execution_seq":0}
{"type":"attach","session_id":"...","terminal_id":"...","last_seq":42,"last_execution_seq":9}
{"type":"stdin","terminal_id":"...","data":"cHdkCg=="}
{"type":"resize","terminal_id":"...","cols":140,"rows":40}
{"type":"signal","terminal_id":"...","signal":"SIGINT"}
{"type":"heartbeat","terminal_id":"..."}
```

`data` 是原始字节的 Base64，禁止假设 UTF-8。服务端帧类型为 `open/stdout/stderr/execution/exit/heartbeat/error`：

```json
{"type":"open","tenant_id":1,"session_id":"...","terminal_id":"uuid","seq":1,"backend":"cube","timestamp":"..."}
{"type":"stdout","terminal_id":"uuid","seq":2,"data":"...","timestamp":"..."}
{"type":"execution","terminal_id":"uuid","execution_seq":10,"status":"started","provider_id":"...","timestamp":"..."}
{"type":"exit","terminal_id":"uuid","seq":25,"exit_code":0,"reason":"process_exit","timestamp":"..."}
{"type":"error","code":"replay_truncated","message":"...","fatal":false}
```

PTY 的 `seq` 与 Agent 技能流的 `execution_seq` 是两个独立单调序列。重连同时携带两个 last-seq；客户端应丢弃重复/倒序帧，并在检测到 gap 或 `replay_truncated` 时显示输出缺口。浏览器每 15 秒收到 WS ping，应用层也可发送 heartbeat；45 秒无 pong 连接会关闭。

输出队列有界，服务端遇到慢消费者时关闭连接，让客户端从环形缓冲重放，不静默丢字节。租约到期、idle/max-runtime/CPU/memory/disk 超限或显式 signal 都会产生可审计的 exit reason。
