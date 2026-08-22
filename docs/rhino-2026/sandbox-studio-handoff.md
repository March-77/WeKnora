# Sandbox Studio 交接文档

更新时间：2026-08-22

## 1. 当前状态

- 开发 worktree：`/Users/zhangzherui/Desktop/WeKnora-rhino-sandbox-studio`
- 分支：`codex/rhino-sandbox-studio`
- 起始基线：`412dcc41c662c9b45698959e0c3c37db5b8dc9d3`
- 原始 `main` worktree 未被开发和测试修改。
- Sandbox Studio 的代码、离线自动化测试、架构图、演示材料和验收文档已经完成。
- 尚未完成的是依赖真实 Cube、E2B 和 Docker 环境的硬验收，不能用 mock 结果替代。

方案原文 `docs/rhino-2026/WeKnora_腾讯犀牛鸟_四课题获奖级方案.md` 是原始 worktree 中用户已有的未跟踪文件，没有擅自复制进本分支。本分支内的实现说明以 [sandbox-studio.md](./sandbox-studio.md) 为入口。

## 2. 已完成范围

### 后端

- 保留既有 `RemoteSandboxClient`，以可选能力扩展 Cube/E2B PTY、流式执行和 workspace。
- Cube/E2B 均实现 PTY open、attach、stdin、resize、SIGINT、SIGTERM、SIGKILL 和 exit。
- 使用服务器逻辑 UUID 隔离 provider PID，授权范围固定为 tenant、session、terminal。
- WebSocket ticket 为 30 秒、一次性、Origin 绑定的随机 capability；JWT/API key 不进入 WS URL。
- PTY 输出使用单调序号、有限 ring、断线租约和 replay；慢消费者会被断开后重连，不会静默丢帧。
- Agent Skill 的一次性 Exec 已接入独立 `ExecutionHub`，Studio 可实时显示技能执行输出。
- workspace 固定为 `/workspace/output`，实现 list/read/write/upload/mkdir/rename/remove。
- 路径处理覆盖 URL decode、NUL、绝对路径、`..`、prefix collision、symlink escape 和新路径最近已存在父目录。
- 已实现文件数、单文件、workspace 总量、终端并发、idle、runtime、CPU、memory、disk 和输出 ring 限制。
- watchdog 执行 TERM→grace→KILL，并把退出原因、资源峰值写入 session audit；stdout/stderr 不入审计库。
- Artifact manifest 使用稳定 SHA-256 身份及内容/MIME/OOXML magic 识别，支持 PPTX、XLSX、HTML。
- workspace 文件接口强制 attachment、`nosniff`、deny CSP、禁止 framing，避免应用同源直接渲染不可信 HTML/SVG。

### 前端

- 新增 Sandbox Studio 路由、聊天入口和全局命令入口。
- 三栏工作台：会话/文件、中间多终端、Preview/Audit；支持拖拽分栏和窄屏降级。
- 集成 xterm、窗口自适应、多个终端、断线重连、seq 去重和 replay gap 提示。
- 文件上传、新建目录、rename、删除和文件树刷新均已接入。
- PPTX、XLSX、HTML 预览已接入；HTML 使用 sandbox iframe，永不启用 `allow-same-origin`。
- 已处理全局拖放、Cmd/Ctrl+K、Wails Cmd/Ctrl+R 与终端焦点冲突。
- Nginx 和 Vite 已配置专用 WebSocket proxy；WS URL 支持应用公开子路径。
- 租户设置已加入 Studio 开关、资源限制、允许扩展名和后端选择。

### Demo、文档与工具

- `examples/skills/presentation-generator`：结构化 JSON 生成 PPTX、manifest 和静态缩略图，原子写入 output root。
- `cmd/sandbox-studio-bench`：通过真实 ticket/WS/PTY 采集首字节样本并输出 P50/P95/max 原始 JSON。
- 可编辑架构图：`assets/topic-2-architecture.drawio`，同时提供 PNG 和嵌入 XML 的 PNG。
- API、部署、benchmark、演示、验收、提交清单和证据目录说明均已写入本目录。

## 3. 自动化验证结果

提交前最后一次结果：

| 项目 | 结果 |
| --- | --- |
| 全量 Go vet/test/build | 通过 |
| Studio service/sandbox/benchmark race | 通过 |
| 前端单元测试 | 408/408 通过 |
| TypeScript | 通过 |
| Vite production build | 通过 |
| Playwright HTML 四项隔离 | 1/1 通过 |
| PPT Skill | 5/5 通过 |
| Cube mock 原生 PTY wire contract | 通过 |
| benchmark ticket→WS→3 samples→SIGTERM | 通过 |
| `git diff --check`、YAML、C4 JSON、架构资产 | 通过 |

当前 shell 预设了 `LOG_FORMAT=json`，而项目把它解释为日志模板。执行全量 Go 测试时必须清除此环境变量，否则既有 Feishu 日志断言会读到字面量 `json`：

```bash
cd /Users/zhangzherui/Desktop/WeKnora-rhino-sandbox-studio
env -u LOG_FORMAT sh -c "go list ./... | grep -v '/docreader/' | xargs go vet && go list ./... | grep -v '/docreader/' | xargs go test -count=1 && go build ./cmd/server && go build ./cmd/sandbox-studio-bench"
```

前端 CI 目标版本是 Node 24：

```bash
cd frontend
npm ci --no-audit --no-fund
npm test
npm run type-check
npm run build
npm run test:e2e
```

## 4. 接手后必须完成的事情

以下均为 P0 硬验收，当前本机缺少外部环境，尚未执行。

### 4.1 Cube 真实 PTY 一致性

准备 `CUBE_API_URL`、`CUBE_PROXY_URL`、`CUBE_TEMPLATE_ID`；私有控制面如需认证，再按部署环境注入 Cube API key。执行：

```bash
CUBE_API_URL=<url> \
CUBE_PROXY_URL=<url> \
CUBE_TEMPLATE_ID=<template> \
go test -tags=integration ./internal/sandbox \
  -run '^TestIntegrationCubePTYConformance$' -count=1 -v -timeout=10m \
  | tee docs/rhino-2026/evidence/cube-pty-conformance.txt
```

该测试必须真实覆盖 open、stdin、resize、disconnect、attach、SIGINT、继续输入和 exit code 7，并自动删除测试 sandbox。

### 4.2 E2B 真实 PTY 一致性

准备 `E2B_INTEGRATION_API_KEY`、`E2B_INTEGRATION_TEMPLATE`；自托管环境另外配置 `E2B_INTEGRATION_API_URL`、`E2B_INTEGRATION_SANDBOX_DOMAIN` 和必要的 gateway/proxy。执行：

```bash
E2B_INTEGRATION_API_KEY=<secret> \
E2B_INTEGRATION_TEMPLATE=<template> \
go test -tags=e2b_integration ./internal/sandbox \
  -run '^TestE2BIntegrationPTYConformance$' -count=1 -v -timeout=10m \
  | tee docs/rhino-2026/evidence/e2b-pty-conformance.txt
```

### 4.3 标准 sandbox 镜像

当前机器有 Docker CLI，但 daemon 未运行。启动可用 daemon 后执行：

```bash
docker build -f docker/Dockerfile.sandbox -t weknora-sandbox-studio:acceptance .
docker run --rm weknora-sandbox-studio:acceptance \
  sh -lc 'ps --version >/dev/null && python3 -c "import PIL,pptx"'
```

随后分别把等价模板发布到 Cube/E2B，并在 provider 控制面设置 CPU、memory、disk 硬限制。应用 watchdog 是第二道限制，不能替代 provider 硬限制。

### 4.4 真实 P50/P95

Cube 和 E2B 必须各使用一个已经绑定对应 sandbox config 的独立会话。session config 一旦 pin，不允许在同一会话直接切换 provider。

```bash
go build -o /tmp/sandbox-studio-bench ./cmd/sandbox-studio-bench

WEKNORA_BENCH_AUTHORIZATION='Bearer <token>' \
/tmp/sandbox-studio-bench \
  --base-url <public-weknora-url> \
  --session-id <owned-session> \
  --sandbox-config-id <config-id> \
  --samples 50 \
  --output docs/rhino-2026/evidence/<cube-or-e2b>-latency.json
```

两轮需保持同一客户端网络位置、sample 数、模板规格和 WeKnora 副本数。不要删除异常样本或提交 mock 数字。

### 4.5 资源与清理验收

分别在 Cube/E2B 中触发并记录：

1. concurrent terminal limit；
2. idle timeout；
3. max runtime；
4. CPU time limit；
5. memory limit；
6. disk limit；
7. WebSocket 断开后租约到期；
8. 服务重启或异常断开后的 sandbox 残留检查。

每次都要核对终端 `exit.reason`、session audit `details.reason`、资源峰值和 provider 实例最终状态一致。原始结果写入 `docs/rhino-2026/evidence/`，凭据、Cookie、ticket 和 Authorization 不得落盘。

### 4.6 Presentation Skill 真链路

在真实 WeKnora 会话中让 Agent 调用 `presentation-generator`：

1. Studio 终端实时显示脚本进度；
2. output 文件树出现 `.pptx`、`.manifest.json`、`.thumbnail.png`；
3. Artifact 列表稳定显示同一 artifact ID；
4. PPTX 正常预览；故意让 PPT renderer 失败时静态缩略图仍可用；
5. 下载文件与 manifest SHA-256 一致。

完整演示顺序见 [sandbox-studio-demo.md](./sandbox-studio-demo.md)。

## 5. 当前问题和已知限制

### P0：外部环境阻塞

- 当前 worktree 没有 `.env`，Cube/E2B 凭据、端点和模板均未提供。
- 当前 Docker daemon 不可用，也没有 `kubectl`/`kind`，无法构建发布模板或做集群残留检查。
- 因此真实双 provider PTY、P95、资源压力、端到端 PPT 和 orphan cleanup 仍不能标记为通过。

### P1：多副本部署限制

- session→sandbox binding 已由 Redis 共享。
- 一次性 WS ticket、live PTY handle、终端 replay ring 和 ExecutionHub 仍是进程内状态。
- 当前生产部署必须使用单 API 副本，或保证 ticket REST、WS upgrade、重连请求粘到同一实例。
- 若需要无粘性的多副本高可用，下一阶段必须实现 Redis-backed ticket、terminal lease/metadata 和跨实例 replay/pub-sub；不要仅增加 replica 数。

### P1：provider 能力边界

- 两个 SDK 的原生 signal 都主要支持 SIGKILL；SIGINT 使用 PTY 控制字符，SIGTERM 使用经过 PID 数字校验的 `kill -TERM <pid>` argv 调用，随后 watchdog 执行 grace 和 SIGKILL。
- Cube SDK 对非正 timeout 会回退到约 60 秒默认值，因此 adapter 显式使用长 stream deadline；真正上限由 Studio max-runtime watchdog 控制。
- 资源采样依赖模板中的 `ps`、`du` 和 `/proc` 可见性，是 best effort；provider 模板/control plane 的硬限制必须先配置。
- 现有租户 Studio 配置保存在 JSONB 中，MessageArtifact 也是 JSONB，因此本实现没有数据库 migration。

### P2：非阻塞项

- Vite production build 仍会报告既有大型 vendor chunk 警告；Sandbox Studio 自身已经按路由动态加载，不影响本次验收。
- 架构 PNG 用于预览，后续编辑请修改 `.drawio` 源文件后重新导出，不要只改 PNG。

## 6. 关键代码位置

| 范围 | 位置 |
| --- | --- |
| PTY 中立契约与流生命周期 | `internal/sandbox/terminal.go` |
| Cube/E2B PTY adapter | `internal/sandbox/cube_terminal.go`、`e2b_terminal.go` |
| Agent 流式执行与 replay hub | `internal/sandbox/*_streaming.go`、`execution_hub.go` |
| 安全 workspace | `internal/sandbox/studio_workspace.go`、`internal/application/service/sandbox_studio_path.go` |
| Studio service、ticket、registry、watchdog | `internal/application/service/sandbox_studio*.go` |
| REST/WS handler 与路由 | `internal/handler/sandbox_studio.go`、`internal/router/routes_sandbox_studio.go` |
| Artifact manifest | `internal/artifact/`、`internal/application/service/artifact_collector.go` |
| Studio 前端 | `frontend/src/views/sandbox-studio/`、`components/sandbox-studio/`、`composables/useSandboxTerminal.ts` |
| 前端协议 reducer | `frontend/src/features/sandbox-studio/` |
| HTML 隔离浏览器测试 | `frontend/e2e/sandbox-html-isolation.spec.ts` |
| Presentation Skill | `examples/skills/presentation-generator/` |
| Benchmark | `cmd/sandbox-studio-bench/` |

## 7. 完成交接的判定

只有以下证据齐全后，才可将 [sandbox-studio-acceptance.md](./sandbox-studio-acceptance.md) 中的硬验收状态改为“全部通过”：

- Cube/E2B 两份真实 PTY conformance 日志；
- Cube/E2B 两份原始 latency JSON；
- 两后端六类资源/租约限制结果；
- 标准镜像和模板版本、资源规格；
- Presentation Skill 真链路证据；
- provider 无残留实例检查；
- `environment.md` 记录 commit、UTC 时间、region、网络位置、模板和副本数。

证据命名规则见 [evidence/README.md](./evidence/README.md)。
