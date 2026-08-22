# Sandbox Studio 实施说明

Sandbox Studio 是会话级、租户隔离的远端沙箱工作台。它在不改变既有一次性 `RemoteSandboxClient.Exec` 契约的前提下，为 CubeSandbox 与 E2B 增加统一 PTY、受控文件工作区、制品预览、执行流和审计能力。入口为聊天页“打开沙箱工作台”或 `/platform/sandbox-studio/:sessionId`。

![Sandbox Studio 架构](./assets/topic-2-architecture.png)

可编辑架构源为 [`assets/topic-2-architecture.drawio`](./assets/topic-2-architecture.drawio)，带源数据的可审阅图片为 [`assets/topic-2-architecture.drawio.png`](./assets/topic-2-architecture.drawio.png)。

## 已实现范围

| 能力 | 实现 |
| --- | --- |
| 双后端终端 | `RemoteTerminalCapable` 可选扩展；Cube/E2B 均支持 Open、Attach、stdin、resize、SIGINT/SIGTERM/SIGKILL、exit |
| 逻辑终端身份 | 服务端生成 UUID，并绑定 tenant、session、sandbox config、provider PID；客户端从不以 PID 授权 |
| 断线恢复 | PTY 帧单调 `seq`、有界字节环、短租约、`last_seq` 续传；Agent 执行流使用独立 `execution_seq` |
| Agent 联动 | 既有 Skill 的流式执行发布到 `ExecutionHub`，Studio 在同一终端视图展示 stdout/stderr/exit |
| 受控文件 | 根目录固定 `/workspace/output`；重复 URL 解码、拒绝 NUL/绝对路径/`..`，并在最终操作前执行 realpath/最近存在父目录裁决 |
| 配额与治理 | 并发、空闲、最长运行、单文件、总空间、文件数、输出环、CPU 时间、内存、磁盘均有有限默认值与上限 |
| 制品 | MIME-first 清单，PPTX/XLSX/HTML/image/text；PPTX 生成静态缩略图作为渲染失败回退 |
| 安全预览 | HTML 只进入无 `allow-same-origin` 的 sandbox iframe，注入 deny-by-default CSP，不进入主 DOM |
| 审计 | 终端、命令、文件、拒绝事件写 session scope；命令摘要脱敏，stdout/stderr 不入库，记录退出原因与资源峰值 |
| 前端 | xterm.js、多终端页签、Cube/E2B 对比模式、可拖拽三栏、窄屏抽屉、文件 CRUD、预览与审计分页 |
| PPT Skill | `examples/skills/presentation-generator` 原子生成 PPTX、manifest 和被动 PNG 缩略图 |

## 安全边界

- 每个 REST 请求先执行严格的 `GetOwnedSession`；猜测其他租户的 session/terminal ID 与资源不存在同样返回 404。
- 浏览器先用正常 Authorization/API Key 请求 30 秒、一次性、Origin 绑定的 opaque ticket，再升级 WebSocket；JWT 不出现在 URL。
- 服务端忽略客户端声称的 tenant 身份，以 ticket 恢复的 tenant/user/session 为准；每帧仍校验 session 与 terminal 范围。
- 上传和 rename 同时验证源、目标；已存在路径解析符号链接，新路径解析最近已存在父目录，并在操作前重验。
- HTML iframe 禁止 same-origin、顶层导航和主站鉴权访问；浏览器自动化覆盖 parent DOM、Cookie、localStorage、authenticated API 四项探针。
- provider 模板/控制面资源限制是第一道硬限制；2 秒资源采样 watchdog 是租户策略的第二道限制，超限执行 TERM、宽限期、KILL。

## 代码导航

- 中立契约和 provider adapter：`internal/sandbox/terminal.go`、`cube_terminal.go`、`e2b_terminal.go`
- 工作区裁决：`internal/sandbox/studio_workspace.go`、`internal/application/service/sandbox_studio_path.go`
- Studio 服务与终端注册表：`internal/application/service/sandbox_studio*.go`
- HTTP/WS：`internal/handler/sandbox_studio.go`、`internal/router/routes_sandbox_studio.go`
- 前端：`frontend/src/views/sandbox-studio/`、`frontend/src/components/sandbox-studio/`
- 协议：[sandbox-studio-api.md](./sandbox-studio-api.md)
- 部署：[sandbox-studio-deployment.md](./sandbox-studio-deployment.md)
- 验收：[sandbox-studio-acceptance.md](./sandbox-studio-acceptance.md)
- 交接与待办：[sandbox-studio-handoff.md](./sandbox-studio-handoff.md)

## 设计约束

Studio 当前只允许启用的 Cube/E2B tenant sandbox config。会话第一次打开时固定配置；已固定的会话不会原地切换 provider。双后端比较使用两个分别固定 Cube/E2B 的会话，避免把一个逻辑终端或文件系统跨 provider 迁移。

终端 live handle、ticket 和 replay ring 是进程内状态。单副本无需额外配置；多副本必须对 Studio ticket、WS 和后续重连采用同一实例的粘性路由。Redis 继续负责已有 session→sandbox 绑定，但不复制 live PTY 流。
