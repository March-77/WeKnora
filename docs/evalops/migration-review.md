# 主线合并与迁移历史审查

2026-09-06 验证更新：新 worktree 已通过 SQLite 空库→16、主线 13→16、usage/预算保留和 16→15→14→13→16；PostgreSQL 17.2 的非检索模式，以及 PostgreSQL 17.9 的 vector 0.8.1/pg_search 0.22.2/pg_trgm 1.6 扩展模式均已验证空库→94、主线 91→94。续轮还通过 PostgreSQL 94→91→94 与主线消息 usage 保留，扩展安装状态和 halfvec 运算通过。回退会删除 EvalOps 表及其数据，测试不将回退描述为数据保留。旧撞号版本桥接仍未验证且不属于用户当前数据库范围。详细证据见 [续轮验证记录](validation-2026-09-06-phase2.md)。下文的“未执行”描述保留为前轮历史状态。

状态：用户已确认从未启动旧评测分支，也没有需要保留的旧分支数据库。该确认已解除迁移历史阻塞。2026-09-06 重新 fetch 后，远端 main 仍为 3d3bb7f6；已完成本地合并提交 e88f807e。

本轮开始时工作区干净。目标远程提交为 cc7735aa，origin/main 为 3d3bb7f6。
本地新建跟踪 codex/rhino-evalops，没有修改 main 指针。合并引入主线 157 个提交，目标分支独有 1 个提交。

| 引擎 | 版本 | 旧 EvalOps 分支 | origin/main |
|---|---|---|---|
| SQLite | 12 | evaluation_* 四张表 | messages.usage |
| SQLite | 13 | model_call_ledgers / model_price_versions | mcp_tool_approvals.enabled |
| PostgreSQL | 85 | evaluation_* 四张表 | messages.usage |
| PostgreSQL | 86 | model_call_ledgers / model_price_versions | tenant_skills / tenant_skill_snapshots |

golang-migrate 只保存当前版本和 dirty 标志，没有每个脚本的文件名或内容哈希。旧分支 DB=86 不能被当成主线 DB=86。仅重编号会让这些数据库跳过主线 85/86，后续 87+ 对 tenant_skills 的 ALTER 会失败。

本轮未启动数据库、未运行迁移，也未读取或修改现有业务数据。采用追加编号方案的依据是用户明确确认没有运行过旧分支，而非从本地文件推断部署历史。

## 已实施方案

主线全部历史迁移保留原文件与原内容。最终顺序如下：

| 功能 | SQLite | PostgreSQL |
|---|---|---|
| 主线当前末尾 | 13 mcp_tool_enabled | 91 mcp_tool_enabled |
| 评测任务、案例、阶段、指标 | 14 evalops | 92 evalops |
| 模型台账与价格版本 | 15 model_observability | 93 model_observability |
| 持久化预算与上游请求数 | 16 evaluation_budget | 94 evaluation_budget |

旧 EvalOps SQL 在合并提交中仅改名，内容未变；后续将 SQLite 脚本注释中的 PostgreSQL 对应版本更新为 92。新增预算 SQL 已进入两个引擎各自的自动迁移目录，旧 pending 副本已移除。没有执行 migrate force、重写数据库版本或硬重置分支。

本方案支持空库和主线数据库向前升级。若第三方曾部署旧分支的撞号迁移，其数据库不属于本次已确认范围，不能直接套用；应先备份并单独设计补齐主线结构的桥接方案。

已补充 SQLite 主线 13→16 保留 messages.usage 的升级测试、预算数据重复启动保留检查，以及两引擎编号唯一/上下行脚本配对检查。SQLite 全量 schema 预期更新为 16。上述测试均未执行；PostgreSQL 和 SQLite 的实际升级验证仍待后续验证阶段。

本轮仅静态检查了迁移文件名及内容：没有重复编号、没有缺失配对脚本，主线已有迁移与 origin/main 内容一致。这些检查不等于数据库升级测试通过。

普通前端冲突已合并：保留主线的模型使用位置/删除保护和统一设置路由，同时保留 EvalOps 用量面板与深链接 view 参数。
