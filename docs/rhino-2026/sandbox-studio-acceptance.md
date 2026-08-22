# Sandbox Studio 验收记录

记录日期：2026-08-22。代码基线：`412dcc41c662c9b45698959e0c3c37db5b8dc9d3`，分支：`codex/rhino-sandbox-studio`，独立 worktree：`/Users/zhangzherui/Desktop/WeKnora-rhino-sandbox-studio`。

## 自动化结果

| 验收项 | 结果 | 证据/命令 |
| --- | --- | --- |
| 全量 Go vet/test/build | 通过 | `env -u LOG_FORMAT sh -c "go list ./... \| grep -v '/docreader/' \| xargs go vet && go list ./... \| grep -v '/docreader/' \| xargs go test -count=1 && go build ./cmd/server && go build ./cmd/sandbox-studio-bench"` |
| Go Studio/adapter/service/router | 通过 | `go test ./internal/sandbox ./internal/application/service ./internal/handler ./internal/router -count=1`；Cube mock 还断言原生 PTY Start/Connect/Input/Resize/Signal wire payload、超时和用户头 |
| Studio race 检查 | 通过 | `go test -race ./internal/application/service ./internal/sandbox ./cmd/sandbox-studio-bench -run 'SandboxStudio\|ExecutionHub\|StudioWorkspace\|Terminal\|RunExercises' -count=1` |
| 基准 CLI | 通过 | `go test ./cmd/sandbox-studio-bench -count=1`；本地协议测试完整走 ticket→WS open→3 样本→SIGTERM，并覆盖 LocalHub public subpath |
| 路径与 symlink escape | 通过 | `studio_workspace_test.go`、`sandbox_studio_path_test.go` |
| ticket one-use/Origin/expiry | 通过 | `sandbox_studio_ticket_test.go` |
| terminal replay、租户隔离、命令脱敏 | 通过 | 慢消费者主动重连、独立 seq、跨 tenant/session not-found、Authorization/Cookie 脱敏；另验证 output-before-exit、detach 不误报 exit、握手后脱离 HTTP ctx、PID/信号 argv 不可注入 |
| watchdog 终止与审计一致性 | 通过 | CPU、memory、disk、max-runtime、idle 五类均验证 TERM→KILL、exit reason、资源峰值与 session audit 一致 |
| 直接文件 URL 防同源渲染 | 通过 | handler 测试断言 attachment、deny CSP、DENY framing、nosniff、no-store |
| 前端单测 | 通过，408/408 | `cd frontend && npm test` |
| TypeScript | 通过 | `cd frontend && npm run type-check` |
| 前端生产构建 | 通过 | `cd frontend && npm run build` |
| HTML 四项隔离 | 通过，1/1 | `cd frontend && npm run test:e2e`；parent DOM/Cookie/localStorage/auth API 全部不可达 |
| PPT Skill | 通过，5/5 | `python3 -m unittest discover -s examples/skills/presentation-generator/tests -v` |
| 标准模板镜像构建 | 待外部环境 | 当前主机没有 Docker daemon；Dockerfile 已固定 Pillow/python-pptx 并安装 watchdog 所需 `procps` |
| 架构图 | 通过 | draw.io validator：0 error、0 warning、0 crossing、0 overlap |
| Cube live PTY | 环境跳过 | 缺少 `CUBE_API_URL`、`CUBE_TEMPLATE_ID`；测试已编译：`TestIntegrationCubePTYConformance` |
| E2B live PTY | 环境跳过 | 缺少 API key/template；测试已编译：`TestE2BIntegrationPTYConformance` |
| 真实 P50/P95/峰值 | 待外部环境 | 仓库已提供 `cmd/sandbox-studio-bench`，不得以 mock 数字替代 |

当前桌面 shell 预设 `LOG_FORMAT=json`；本项目把该变量解释为日志模板，因此既有 Feishu 日志断言会只看到字面量 `json`。全量测试按 CI 语义清空该外部变量后通过，产品代码未为此修改。

## 完成定义

功能验收要求：同一拥有者会话可打开终端、输入、resize、Ctrl-C、断线重连；Cube/E2B 行为一致；Agent 运行 presentation-generator 时 Studio 实时显示技能输出，产物列表出现 PPTX 和 manifest，PPTX 渲染失败时静态缩略图可用；文件上传、创建目录、rename、删除均局限 output root；审计能按 session 分页并解释退出原因。

安全验收要求：跨租户 session/terminal 猜测为 404；ticket 一次性、30 秒、Origin 绑定；JWT 不进 WS URL；双编码 traversal、绝对路径、NUL、symlink escape 全拒绝；HTML 四项探针全失败；审计和错误中没有 token/secret/stdout。

资源验收要求：provider 硬限制与租户限制同时配置；并发、idle、runtime、CPU、memory、disk 各触发一次；终端 exit reason、审计 reason 和清理后的 provider 实例状态一致，无残留 sandbox。

## 真实环境补验命令

```bash
CUBE_API_URL=<url> CUBE_PROXY_URL=<url> CUBE_TEMPLATE_ID=<id> \
  go test -tags=integration ./internal/sandbox -run '^TestIntegrationCubePTYConformance$' -count=1 -v -timeout=10m

E2B_INTEGRATION_API_KEY=<secret> E2B_INTEGRATION_TEMPLATE=<template> \
  go test -tags=e2b_integration ./internal/sandbox -run '^TestE2BIntegrationPTYConformance$' -count=1 -v -timeout=10m
```

真实验收结果写入 `docs/rhino-2026/evidence/`。只有上述两项、两份 benchmark 原始 JSON、资源压力和残留实例检查都通过后，才能把硬验收状态改为“全部通过”。
