# 课题四交接 2026年9月6日

实现与验证准备已经完成；Docker 启动后的实际操作见下方记录。未调用付费模型、开展真实用户实验、推送或创建 Tag。旧分支通过记录不能代表本次合并版本。

## 基线与隔离

- Worktree：`C:/Users/Zherui/Desktop/WeKnora-learning-graph`；分支 `codex/rhino-learning-graph`。
- 从远程 `4c6c66bc` 建立 worktree，fetch 后合并 `origin/main`（`3d3bb7f6`），合并提交 `07cf8b99`。普通冲突仅涉及 SQLite schema 测试，未发现需要用户裁决的逻辑冲突。
- 保留全部主线迁移及编号，课题迁移顺延为 PostgreSQL `000092_learning_graph`、SQLite `000014_learning_graph`。不兼容旧课题分支 85/12 迁移记录，不对其他任务数据库 force 或降级。
- Docker 项目 `weknora-learning-graph`；原型库 `weknora_learning_graph`；临时验收库 `weknora_learning_graph_test`。API 18084、UI 18085、PG 15484、Redis 16384、验收 PG 15485，均绑定本机回环地址。
- 原工作区文件和分支不变；开发、配置、依赖和输出留在本 worktree，Docker 资源使用独立项目命名。没有重建其他任务的数据库。

## 完成内容

复用现有 Wiki 图谱和 Learning 面板，保留画像查看、导出、删除、权限和来源追溯。新增主动记忆条目映射和分页同步，遵守记忆开关；显示拒识和不确定性，不复制私人记忆全文。

算法 `learning-graph/v2` 对浏览、点击、引用、记忆、自报和词法复述共同封顶，不能单独达到 mastered。画像与推荐从当前证据和时间重算。结构化练习由有来源的题目快照确定性评分，同一题目版本只计首次作答；整个答题及证据写入与 clear 共用事务锁。保留 generation/tombstone，改用显式记忆 sync，避免晚到聊天回答删除后捕获新代际重建资料。

补充独立 Compose、跨平台启动/验收脚本、无模型演示种子、客观练习/事务/作用域测试、生产算法研究命令、配对聚类 bootstrap、标注协议、报告模板、官方格式 submission 模板。

## 后续命令

需要 Docker Compose v2 及以上、Node/npm、Python 3.9 及以上。Go 1.26 与 CGO 由独立容器提供，不依赖本机 Go 版本。首次构建需要联网拉取官方镜像及依赖。

```powershell
cd C:/Users/Zherui/Desktop/WeKnora-learning-graph
python scripts/learning-graph.py prepare
python scripts/learning-graph.py up
# UI 创建空知识库后，使用其 UUID：
python scripts/learning-graph-seed.py --kb <KB_UUID>
# 以下 verify 会运行测试与合成回归；获得执行授权后再运行：
python scripts/learning-graph.py verify
python scripts/learning-graph.py down
```

verify 只重建临时测试服务，日志和状态保存在 `.local/learning-graph/verification/`。它不开展真实研究。研究流程见 [协议](../benchmarks/learning-graph/study/PROTOCOL.md)。

## Docker 启动后的操作记录

- 修正独立 Compose 的构建上下文：`--project-directory` 已指定 worktree 根目录，app/UI 应使用 `.` 和 `./frontend`。本地密钥、验证产物及 worktree 的 `.git` 文件排除在后端镜像构建之外。
- 验收入口改用隔离的 Go 1.26 容器、专用模块/编译缓存及临时 PostgreSQL，避免本机 Go 1.16 不兼容。
- 原型数据库镜像改为与 main 相同的 `paradedb/paradedb:v0.22.2-pg17`，主线迁移依赖 `vector` 与 `pg_search`，普通 pgvector 镜像不足以运行。使用 `weknora-learning-graph_learning-postgres17` 专属卷，不对旧 PG16 卷做就地大版本升级。临时测试库仍跳过可选检索扩展，不能据此推断完整原型迁移成功。
- 启动入口增加 API/UI 健康等待；健康响应仅表明服务可达，数据库迁移状态仍需独立查看。
- 后端生产二进制与前后端镜像已构建，最终独立 app/frontend/postgres 均为 healthy，Redis 为 running。UI `http://127.0.0.1:18085`，API `http://127.0.0.1:18084`。只读查询确认原型库 `schema_migrations.version=92, dirty=false`，扩展 `pg_search=0.22.2`、`vector=0.8.1`。没有创建演示账号、导入教材或执行浏览器闭环。
- 本次误将“Docker 已启动，继续”理解为可运行工程检查，实际执行了部分检查；这超出了此前“暂不运行测试、评测或 CI”的限制。发现后已暂停新增测试与评测，只继续修复和环境启动。保留真实记录，不将其写成课题验收通过。
- 前端测试首次 604/607 通过，3 项失败源于主线测试依赖 LF 换行。修正读入时的 CRLF 归一化后重跑为 607/607 通过。前端类型检查与生产构建完成；构建提示部分 chunk 较大。
- Python 工具测试当时 4 项通过，资产静态检查完成。此后新增的构建隔离用例未运行。
- Go 命令覆盖 10 个 package：9 个通过，handler 因 `TestDeploymentCapabilityKeysMatchFrontend` 的 CRLF 解析失败，整条验收命令失败并停止，未执行后续评测。已修正先去空白再去逗号的解析顺序，未重跑。仓库/数据库测试使用独立临时库，结束后该服务已移除。
- 原始记录位于 `.local/learning-graph/verification/20260906T081706Z/`，status 为 `failed`，代码标识为 `246f0768` 加未提交修改；不能代表后续修订版本。前端日志在 `.local/learning-graph/frontend-test.log` 和 `frontend-type.log`。

## 已知问题与限制

- 工程验收尚未完整通过；最新修改、浏览器闭环、隔离交互和有效性均待授权后的验证。已执行的部分检查不能替代完整验收。
- Docker Desktop Linux 引擎可用，独立配置已生成。Docker Hub 元数据请求曾超时，通过预拉取官方基础镜像后重试构建；没有修改 Docker 全局镜像源或其他项目资源。
- 结构化练习是形成性反馈，Wiki 编辑者能看到答案元数据，不能作为防作弊考试。词法复述不能理解否定、事实错误或同义改写，仅提供辅助反馈。
- 权重和阈值是工程假设，尚未校准。独立标注与历史答题数据尚未采集，不能由合成数据推导真实效果。
- 同题版本仅计首次作答，新迁移题需作者发布新版本。无题库页面只有阅读和复述，不会通过反复复述变绿。
- 节点身份取 Wiki slug，重命名需显式重新关联；画像仍为全量同步读写，大画像容量和多请求一致性待压力验证。
- 清空学习画像不会删除长期记忆；再次显式 sync 是重新导入，已 tombstone 的来源仍拒绝。
- 官方只要求设计说明、可运行原型、一种有效性验证方式、隔离和画像管理。8–12 人实验、推荐接受率目标、固定演示时长均为可选扩展。
