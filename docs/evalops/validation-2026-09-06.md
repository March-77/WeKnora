# 2026-09-06 离线验证记录

这是第一阶段的历史记录，以下限制和未执行项描述当时状态。续轮补充的修复与验证见 [第二阶段记录](validation-2026-09-06-phase2.md)，历史日志和校验值不覆盖。

## 结论与证据

本轮只做依赖安装、编译、离线测试和临时数据库验证。真实评测的质量、成本和缓存收益仍无实测结论。原始日志保存在新 worktree 的 `artifacts/validation/`，包含失败轮次、修复轮次、可执行文件及停止后的临时 PostgreSQL 数据目录；该目录已忽略，不应提交数据库和二进制。关键日志校验值与测试计数见 [机器可读记录](validation-2026-09-06.json)。

代码起点为本地 `4cf4e61ecccf038625d67faa1d0abd2a3f8174c4`，新分支 `codex/rhino-evalops-validation`，原工作区不变。Linux 使用从该 worktree 导出的源码副本 `/root/evalops-validation`，位于 WSL Ubuntu 的 Linux 文件系统，以免 NTFS 权限/锁行为干扰 POSIX 测试；同步本轮修复后最终测试使用 `-count=1`，未使用远程 checkout。

## 环境与复跑命令

Windows：Go 1.26.0、MinGW GCC 14.2.0、Node 22.22.0/npm 10.9.4、Python 3.13.11 隔离 venv、PostgreSQL 17.2 临时实例。Go/Node/PostgreSQL 解压至 `C:/Users/Zherui/.codex/tmp/evalops-tools`，没有替换系统 Go 1.16 或 Node 24。显式覆盖旧 GOROOT 与带尾空格的 GOPATH；为 `python3` 配置 venv 可执行入口，避免命中 Windows Store 占位程序。

WSL Ubuntu 24.04：Go 1.26.0、GCC 13.3.0、Node 22.22.0、Python 3.12 venv，安装 build-essential、libsqlite3-dev、packaging、PyYAML、pyarrow 21.0.0。仅获取开发依赖，没有下载评测数据或模型。

在匹配的工具链环境下执行：

```bash
python -m pip install -r scripts/evalops/requirements.txt packaging PyYAML
npm ci --prefix frontend
GOFLAGS='-p=2 -count=1' python scripts/evalops/suite.py test --output artifacts/validation/linux-final
npm run type-check --prefix frontend
npm run build --prefix frontend
go build -o artifacts/validation/server ./cmd/server
cd cli
go test -json -count=1 ./...
go vet ./...
go build -o ../artifacts/validation/weknora .
```

Windows 需 SQLite C 头文件：本轮从锁定的 `go-sqlite3 v1.14.24` 复制 `sqlite3-binding.h` 为隔离 include 目录下的 `sqlite3.h`，同时复制 `sqlite3ext.h`，通过 `CGO_CFLAGS=-I<include目录>` 指定。完整服务端链接 DuckDB 时使用：

```powershell
go build -ldflags=-extldflags=-lpthread -o artifacts/validation/server.exe ./cmd/server
```

只设置 `CGO_LDFLAGS=-lpthread` 仍失败；末尾外部链接参数已验证成功。这是本机工具链配置，没有修改或跳过 SQLite/DuckDB 实现。

## 检查结果

| 检查 | 结果 | 证据（相对于 artifacts/validation） |
|---|---|---|
| 最终 Linux 离线专项 | adapters/backend/client/cli/frontend 全部 exit 0 | `linux-final/checks.json` 和同目录五个 log |
| Python | 12 项通过 | `linux-final/adapters.log` |
| 前端专项 | 19 项通过 | `linux-final/frontend.log`、`round4/frontend.log` |
| 前端类型检查 | exit 0 | `frontend-types.log` |
| 前端生产构建 | exit 0，资源包大小提示 | `frontend-build.log` |
| Windows CLI 全模块/静态检查/构建 | 全部 exit 0 | `cli-all-final-checks.json`、`cli-all-final.log`、`cli-vet-final.log`、`cli-build-final.log` |
| Windows 服务端构建 | exit 0 | `server-build-verified.log` |
| Linux 服务端构建 | exit 0 | `linux-server-build-verified.log` |
| SQLite + PostgreSQL 数据库包 | 6 个顶层测试通过，无跳过 | `database.log` |
| Windows 修复后定向后端检查 | exit 0 | `backend-fixed.log` |

`go test` 通过不包括跳过测试。Linux 明确跳过：4 个有真实 API 调用的 RemoteAPIChat 子测试、2 个 Memory 模型评测、一个仅供子进程执行的恢复 helper、一个在 root 下无效的 Unix 不可读文件测试、一个原有不可 mock 的向量库连接测试、未提供 DSN 的 PostgreSQL 测试。PostgreSQL 测试在单独临时实例命令中已通过；helper 已由恢复测试在子进程执行。其他跳过项不算通过。Windows CLI 的 Unix 文件权限测试按平台跳过。无测试文件的包单独计数，不算测试通过数。

Windows 曾出现一次 `TestSave_AtomicReplace` 重命名 Access denied；未修改原子写逻辑，之后定向 20 次复跑和全模块复跑通过。保留失败日志，不能据此证明任何环境下均无文件占用问题。

Linux `npm ci` 自带审计报告 9 项依赖告警（2 moderate、7 high）；本轮只修复锁同步，未做全仓依赖安全升级或宣称审计通过，见 `linux-npm.log`。

## 数据库与恢复

PostgreSQL 在 `127.0.0.1:55439` 新建无业务数据的实例，用户 `evalops`。测试通过以下显式开关连接管理库，每个场景创建随机 `evalops_test_*` 库，结束后删除；不迁移管理库。

```powershell
$env:EVALOPS_TEST_POSTGRES_DSN = 'postgres://evalops@127.0.0.1:55439/postgres?sslmode=disable'
go test -json -count=1 ./internal/database
```

`TestEvalOpsPostgresMigrations` 验证空库 0→94 与主线历史 0→91→94，迁移版本 clean、EvalOps/账本/价格/预算表存在、消息 usage 保留、重复启动迁移不清零预算。使用 `options=-c app.skip_embedding=true`，这是现有非 PostgreSQL 检索模式，不能代表 pgvector/pg_search 扩展路径通过。测试库已清理，实例已停止，见 `pg-cleanup.log`。

SQLite 包实际运行空库和旧版本升级，包括 13→16 的 usage/预算保留。新增 `TestEvaluationRecoveryAcrossProcessExit`：

1. 子进程用生产迁移创建磁盘 SQLite 库，经生产仓储保存两个微型合成 case、生成 checkpoint、一次预算预留及临时资源租约，然后 `os.Exit(23)`，不执行正常连接关闭。
2. 新子进程重复启动迁移，检查相同 run ID，取得过期租约；成功 case 不可重新领取，checkpoint 保留。旧 owner 的 run/case 终态写入失败；只能再预留一次预算，第三次被拒绝；写入终态与资源释放标记。
3. 第三个子进程再次打开数据库，复核 attempt=2、成功状态、checkpoint、预算 2 calls/20 nanos 与租户隔离。

租约使用已过期时间构造，未等待真实 15 分钟。没有模型、实际评测或 app/asynq 启动，未验证完整恢复调度、模型账本重复消除或真实 KB 删除。**20 nanos 是测试断言，不是实测模型费用。**

## 修复与未覆盖

本轮改动包括前端锁、独立 client 模块测试、离线模型开关、可靠日志、CLI 可移植路径校验、固定烟测 LF、CRLF 契约解析、SQLite 测试连接清理、新增迁移/恢复测试及 Go 1.26 gofmt。失败日志保留在 round1～round4、cli-all.log、server-build*.log；Linux 初轮 CLI 哈希失败来自导出副本仍为 CRLF，同步 LF 后最终轮通过，锁内哈希未更改。

未覆盖：真实质量回归与退化阻断、quick/full、许可/完整数据准备、真实模型/价格/账本、官方 scorer、Embedding/Wiki 缓存收益、完整应用/队列重启、PostgreSQL 向量扩展、迁移 down/回滚、旧冲突版本桥接、远程 CI 和 required checks。Windows 全后端专项仍有 Docker npipe、POSIX shell/权限条件不能视作通过；Linux 通过范围不外推至这些路径。

本轮没有真实模型调用、真实评测、完整数据集下载、远程 CI、推送或 Tag。报告模板和 submission.yaml 不填入模拟结果或未验证结论。
