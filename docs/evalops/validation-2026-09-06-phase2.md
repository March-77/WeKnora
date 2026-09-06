# 2026-09-06 续轮离线验证记录

本轮继续使用 `C:/Users/Zherui/Desktop/WeKnora-evalops-validation`，分支 `codex/rhino-evalops-validation`，起点仍为本地未推送实现 `4cf4e61ecccf038625d67faa1d0abd2a3f8174c4`。没有从远程另建源码，也没有修改原工作区或 main。

结论：专项回归、编译、迁移和本地桩恢复通过；真实质量、真实模型费用与缓存收益仍未测量。没有执行真实模型调用、真实评测、完整数据集下载、远程 CI、推送或 Tag。合成测试结果不填入报告模板、基线或 submission.yaml。

原始日志及本机启动检查脚本保存在忽略的 `artifacts/validation/phase2/`。失败日志保留；[机器可读记录](validation-2026-09-06-phase2.json) 保存退出码、计数、日志 SHA256 与源码 SHA256。[首轮历史记录](validation-2026-09-06.md) 的结果和限制不覆盖。

## 实际结果

| 检查 | 结果 | 证据（相对于 artifacts/validation/phase2） |
|---|---|---|
| Windows 专项五组 | adapters/backend/client/cli/frontend 全部 exit 0 | `windows-final/checks.json` |
| Linux 专项五组 | 同上，源码来自本 worktree | `linux-final/checks.json` |
| Go 后端顶层测试 | Windows 2880 通过/6 跳过；Linux 2878 通过/8 跳过，无失败 | 两目录 `backend.log` |
| Python、独立 client、EvalOps CLI | 分别 12、15、13 项通过 | 两目录对应 log |
| 前端升级后 | 19 项测试、type-check、生产 build 全部 exit 0 | `frontend-checks.json` 和对应 log |
| npm 已知依赖告警 | 9 项（7 high/2 moderate）修复至 0；按原 semver 范围，无 force major 升级 | `npm-audit-before.json`、`npm-audit-fix.log`、`npm-ci.log` |
| Windows/Linux 最新服务端构建 | exit 0，包含停止路径修复 | `server-windows-build-final.*`、`server-build-final.*` |
| 相关包静态检查 | `go vet ./cmd/server ./internal/container ./internal/application/service ./internal/database` exit 0 | `go-vet.*` |
| 扩展数据库迁移 | 空库/主线升级、回退重做、主线 usage 保留通过 | `database-extensions.log`、`windows-final/backend.log` |
| Redis worker 跨进程恢复 | RAG、纯检索、模型配置漂移三种场景通过 | `worker-platform-fixed.log` 的 service 包、`windows-final/backend.log` |
| 无外网完整服务 | 健康检查 200、SIGKILL exit 137、新进程健康检查 200、正常停止 exit 0、SQLite 版本/哨兵保留 | `server-boot-final.json`、`server-final-complete.log`、`server-final-health-*.log` |

顶层测试计数不叠加子测试，不包含无测试文件的包。Windows 最终专项启用了 PostgreSQL 和 Redis 集成；Linux 未传这两个开关，明确跳过，不能将其计作 Linux 集成通过。两边均跳过四个真实 API 子测试、两个 Memory 真实模型测试、正常调用下的两个子进程 helper、不可读权限测试（Windows chmod 不适用，Linux 以 root 执行）及原有不可 mock 的向量库连接测试。helper 实际由父测试启动。首轮 CLI 全模块测试/vet/build 的证据仍有效，本续轮没有再改 CLI。

## 修复与复现

1. **纯检索 checkpoint 重放。** 第二个 case 在成功阶段和指标提交后退出，旧逻辑要求非空生成答案，导致恢复再次调用并触及保留预算上限，最终 run failed。修改为接受完整纯检索 checkpoint 的空答案，拒绝 null 输出和缺失指标。复现失败见 `worker-before3.log`，修复后同样预算下通过。
2. **启动过早无法恢复。** 原容器只在启动时调用一次 `RecoverRuns`；旧租约未到期时扫描为空，此后没有唤醒。现在启动即扫、每分钟重扫，串行且单次超时 30 秒；资源清理取消并等待扫描退出。测试覆盖启动空扫描、临时错误后继续、在途扫描取消；实际服务日志也观测到间隔一分钟的扫描。
3. **正常停止中断资源清理。** 完整 app 实测 SIGTERM 后 exit 1，日志为 `use of closed network connection`。原因是先手动关闭 listener，使 Serve 返回普通网络错误，main 触发 FATAL。去掉提前关闭，交给 `http.Server.Shutdown` 先关闭监听器再排空请求。最终日志包含 `Successfully cleaned up resource: EvaluationRecovery` 和 `Server has exited`，exit 0。修复前证据为 `server-boot-complete.log`。
4. **Windows 测试环境。** Docker 配置校验固定 Unix 测试端点，不继承用户 Docker Desktop 的 npipe context，不实际连 daemon。POSIX shell 使用 Git 自带 sh，临时路径转换为正斜杠。Python marker 改为任何平台均假的版本条件；chmod 不可读断言在 Windows 明确跳过。这不代表原生 npipe 沙箱已支持。
5. **前端依赖。** 官方 npm registry 支持审计；本机默认镜像不支持 audit API。按既有依赖范围更新 axios、browserslist、dompurify、fast-uri、image-size、less、mermaid、nanoid、postcss 相关锁定依赖，并重做干净安装、19 项测试、类型检查、构建。0 表示本次 registry 返回无已知告警，不是所有安全风险均已消除；资源包大小提示仍存在。

测试搭建中也保留了未使用 import、缺少测试 config、Asynq 不允许直接删除 crashed active 队列，以及 MinGW 链接参数的失败记录。它们经搭建修正后复跑；没有将这些失败写成通过。

## 数据库与恢复边界

PostgreSQL 容器使用 `paradedb/paradedb:v0.22.2-pg17`，实际版本 17.9；扩展 vector 0.8.1、pg_search 0.22.2、pg_trgm 1.6。随机测试库验证 0→94、0→91→94、重复迁移保留预算、94→91→94，主线 messages.usage 保留，扩展已安装且 halfvec 余弦距离运算正常。SQLite 验证 16→15→14→13→16。回退只针对新增三项迁移，**会删除 EvalOps 数据**；未声称无损降级或验证历史撞号桥接。没有修改任何迁移 SQL 来使测试通过。

`TestEvaluationWorkerRecoveryWithRedis` 使用真实 Redis/asynq、生产迁移的 SQLite、EvaluationService、仓储、同步调用账本和 KB 删除 worker。只有模型/索引为本地桩：没有安装模型工厂、模型端点或真实凭据。两个自写微型 case 共享一段合成证据：

- 第一进程完成第一个 case，在第二个 case 成功 checkpoint 持久化后 `os.Exit(23)`；没有正常关闭或重新提交 run。
- 第二进程先确认同一个 run、attempt=1/completed=1，将已持久化租约推进至过期（不等待实际 15 分钟），重复恢复扫描两次，再由真实队列领取新代次。
- RAG/纯检索最终成功；完成 case attempt 保持 1，各 case 账本仅一条，保留的预算为 4 次（含重建索引），run attempt=2。模型漂移场景在重新推理前失败，预算仍保留 3 次。**这些是合成断言，不是实测调用量或成本。**
- 验证旧 owner 无法终态写入、跨租户读取拒绝；注入单文档删除失败后，真正的 KB worker 删除数据库中 KB/knowledge/chunk 行及临时语料文件，验证实际清理，不只检查 released 标志。
- 每例独立 UUID Redis 队列；子进程退出后仅删除该队列的键，不 FLUSHDB。不承诺 checkpoint 提交前窗口、供应商网络重试、真实计费的 exactly-once。

另用 Ubuntu 24.04 容器运行完整 `cmd/server`，和专用 Redis 位于 Docker `--internal` 网络，不能访问外网。配置独立 SQLite、本地存储、Jieba 字典，并用既有 `DUCKDB_SKIP_EXTENSION_LOAD=1` 关闭外部扩展安装。初次漏挂 Jieba 字典引起启动 panic，补齐现有 `JIEBA_DICT_DIR` 配置后复跑；这是运行材料配置，不是源代码缺陷。最终首次/重启健康检查均 200，SIGKILL 后 version=16/dirty=0 与自写持久化哨兵保留，正常停止 exit 0。业务表 models/evaluation_runs/model_call_ledgers 均为 0。该启动检查与带桩 worker 恢复是两组证据，**没有覆盖经 HTTP/CLI 发起的真实评测全链路**。

## 复跑环境

Go 1.26.0、Node 22.22.0/npm 10.9.4；Windows Python 3.13 venv 与 MinGW GCC 14.2、WSL Ubuntu 24.04 Python 3.12 venv/GCC 13.3。Go/Node 沿用首轮隔离工具目录。Windows 完整专项新增 container 包后也需要 DuckDB 的 pthread 外部链接参数：

```powershell
# 先将隔离 Go、Node、venv、D:/Git/usr/bin 加入 PATH，配置正确 GOROOT/GOPATH 和 SQLite include。
$env:GOFLAGS = '-p=3 -count=1 -ldflags=-extldflags=-lpthread'
$env:EVALOPS_TEST_POSTGRES_DSN = 'postgres://<临时用户>:<临时密码>@127.0.0.1:55440/postgres?sslmode=disable'
$env:EVALOPS_TEST_POSTGRES_EMBEDDING = 'true'
$env:EVALOPS_TEST_REDIS_ADDR = '127.0.0.1:56381'
python scripts/evalops/suite.py test --output artifacts/validation/phase2/windows-final
npm audit --json --registry=https://registry.npmjs.org --prefix frontend
npm run type-check --prefix frontend
npm run build --prefix frontend
```

Linux 专项使用 `GOFLAGS='-p=2 -count=1'`。源码通过本地 tar 覆盖同步至 WSL Linux 文件系统，避免 NTFS 权限干扰；最终主程序退出路径另行同步、编译、启动验证。没有从远程分支替换本地未推送实现。

本轮专用 PostgreSQL/Redis/启动容器及内部网络在记录完成后删除，随机 PostgreSQL 测试库已确认无残留；原始日志和停止后的启动测试 SQLite 留在忽略目录便于复核。Docker Desktop 与下载的开发工具/镜像保留。仍待真实模型、真实评测/退化阻断、许可审阅、full、真实缓存实验、官方 scorer、旧撞号桥接及远程 CI；均不能记为通过。
