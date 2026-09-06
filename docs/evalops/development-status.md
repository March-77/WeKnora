# 课题三开发交接（2026-09-06，第二阶段160条后）

**第二阶段真实链路通过，质量仍inconclusive；未建立正式基线，未扩大到640条。** 10条目80原始题/160展开（144生成、16纯检索）全部完成，无失败或自动重试；643次供应商请求，峰时估价¥0.470378，实际账单未知。含此前合计204次评测执行/757次供应商请求，去重原始题80，峰时累计估价¥0.6075492。

人工审阅发现RGB数值子串和引用ID导致2条评分假阳性，另有1条反事实伪答案等于真答案；136条含引用的EM/F1须谨慎解释。原指标协议/分数保留，新增只读诊断与4项测试，Python专项共22项通过。下一步先明确指标审阅/兼容性处理，再进入quick；不能因链路成功自动接受质量基线。

本轮stage2 ¥40、累计¥53保护范围经用户“开始执行”授权；同一campaign已分配¥45.94、未分配¥7.06，历史13笔分配未改。160条checkpoint/分页/模型响应/用量/清理均已核对，Rerank/Judge关闭。源锁与quick/full未改，无新增下载。

详见[第二阶段真实结果](real-results-2026-09-06-stage2.md)、[阶段验证记录](validation-2026-09-06-stage2.md)。工作区/分支仍为WeKnora-evalops-cloud-pilot / codex/rhino-evalops-cloud-pilot，服务源码a236f9c9未变；本轮只增加只读审阅脚本及记录。quick/full/配对/退化/恢复/Rerank/缓存、整套忠实度仍未执行，DuRetrieval独立许可及full源标注异常仍待办。

---

以下为此前阶段历史，状态以顶部最新记录为准。

# 课题三开发交接（2026-09-06，云端 pilot 后）

**已跑通固定云端 API 的真实链路，但未建立正式质量基线。** 首轮 10 条目共20原始题/40展开评测，发现并修复空检索查询和日志格式缺陷；只补测 CMRC/DuRetrieval 各2条，4条链路通过。首轮缺陷结果完整保留，12个run全为inconclusive，未降阈值、未晋升候选。

合计44条评测执行（20道去重原始题，含4条必要补测）、另2次接口探测；114次供应商请求。CNY峰时保守估算¥0.1371712，周日非峰时估算¥0.0685856，实际供应商账单未知。独立部署当前健康，原工作区/验证工作区和main未修改，没有推送/Tag/远程CI。

新工作区：`C:/Users/Zherui/Desktop/WeKnora-evalops-cloud-pilot`，分支 `codex/rhino-evalops-cloud-pilot`，从本地验证提交 `9f2fba2c45afe4ff6e1037a2764e858be615898b` 创建并包含此前未推送实现。准备提交 `cc82a66b`，查询修复 `a236f9c9`。最终离线专项后端2885通过/8跳过，Python18项通过，服务和CLI编译通过。

全部14个锁定源文件120,091,103字节已校验。独立pilot/stage2和原quick准备结果为20/80/320原始、40/160/640展开，seed2026嵌套关系已实测；原quick/full/source锁未改。160/640未执行。full因176个CMRC偏移异常和1个Hotpot证据索引异常待执行，不改标签换题。CMRC许可已在锁定LICENCE确认；RGB本次非商业由用户确认；DuRetrieval外部许可仍未独立核实，操作者已确认接受本次使用。

详情见[真实结果报告](real-results-2026-09-06-cloud-pilot.md)和[阶段验证/后续费用记录](validation-2026-09-06-cloud-pilot.md)。证据位于新worktree忽略目录 `artifacts/cloud/`。后续仅在链路审阅、相应阶段范围和同一campaign预算内扩大；正式quick候选审阅、配对回归、受控退化、真实在途恢复、Rerank/full/缓存实验均未执行。旧缓存实验入口尚需campaign预算接入，不能直接用于付费实验。LLM Judge、整套忠实度和官方排行榜结果未测。

---

以下为历史交接，其“尚无真实模型”等表述仅描述当时状态。

# 课题三开发交接（2026-09-06，续轮验证后）

当前结论：Windows/Linux 离线专项、前后端编译、数据库扩展与回退重做、本地推理桩配合真实 Redis worker 的跨进程恢复、无外网完整服务启动/重启/退出均已实际验证。**尚无真实模型/评测证据，不能宣称课题验收或质量门禁通过。** 命令、证据和跳过项见 [续轮验证记录](validation-2026-09-06-phase2.md)；[首轮记录](validation-2026-09-06.md) 保留为历史。

## 本轮 worktree 与验证结果

- 先阅读此前的本文件，再从本地 `codex/rhino-evalops` 最新提交 `4cf4e61ecccf038625d67faa1d0abd2a3f8174c4` 创建新 worktree，保留全部未推送实现。
- 位置：`C:/Users/Zherui/Desktop/WeKnora-evalops-validation`；分支：`codex/rhino-evalops-validation`。原工作区、原分支和 main 指针不变。
- 本轮修复和记录保存在该工作分支；没有 fetch、推送、远程 CI、Tag 或发送材料。

| 项目 | 实际结果 |
|---|---|
| Python | 12 项微型格式/脚本契约测试通过 |
| Windows/Linux 专项入口 | `suite.py test` 五组退出码均为 0，`-count=1`；后端顶层 Windows 2880 通过/6 跳过，Linux 2878 通过/8 跳过 |
| CLI 全模块 | Windows `go test -count=1 ./...`、`go vet ./...`、构建通过；Unix 文件权限测试在 Windows 跳过 |
| 前端 | Node 22 干净安装、19 项测试、类型检查和生产构建通过；兼容依赖升级后 npm audit 从 9 项变为 0 项已知告警 |
| 服务端 | 最新修复的 Windows/Linux `cmd/server` 编译与相关包 go vet 通过；Linux 完整服务健康检查、SIGKILL 后重启、正常停止 exit 0 通过 |
| SQLite | 空库→16、主线 13→16、已有 v4 升级、usage 与重复迁移预算保留、16→13→16 通过 |
| PostgreSQL | 17.2 非检索模式及 17.9 扩展模式空库→94、主线 91→94、usage/预算保留通过；后者 vector/pg_search/pg_trgm、halfvec 运算和 94→91→94 通过 |
| SQLite 进程恢复 | 真实迁移的磁盘库；非正常退出后新进程接管同一 run ID，成功案例/checkpoint/预算保留，旧 worker 终态写入拒绝，第三进程复核终态/释放标记通过 |
| Redis worker 恢复 | RAG、纯检索、配置漂移三个场景通过；真实队列/服务/仓储/账本/KB 删除链，推理与索引使用桩；完成案例/检查点无重复调用，预算延续、旧 owner 拒绝、真实行/文件清理通过 |

## 本轮修复

1. 前端依赖锁与 `@intlify/core-base` 声明不同步导致 `npm ci` 失败。
2. 专项入口错误地从根模块执行独立 client 模块；补充屏蔽继承的 DeepSeek/Aliyun/Memory 真实模型测试开关及入口测试。
3. 子进程日志改为实时原始字节写入，避免 Windows 解码失败或长编译期间无日志；缺失可执行文件写日志并计为失败。
4. CLI 在 Windows 接受根路径的缺陷；补充盘符、UNC、目录穿越拒绝和合法嵌套路径测试。
5. 对 SHA256 锁定烟测 JSONL 指定 LF，避免 checkout 改变数据字节；没有修改锁内预期哈希。
6. 前后端能力键测试的 CRLF 解析、SQLite 数据源测试未关闭连接；Go 1.26 gofmt 整理前轮剩余格式。
7. 新增 PostgreSQL 临时库迁移测试和 SQLite 非正常进程退出/恢复测试。
8. 修复纯检索空答案 checkpoint 被忽略导致恢复重放、耗尽预算；增加空答案/不完整指标/null 输出和队列恢复回归。
9. 恢复由仅启动扫描改为启动即扫描并每分钟重扫，单次超时 30 秒，随资源清理取消并等待退出；专项入口覆盖 container 调度测试。
10. 修复 `cmd/server` 提前关闭 listener 导致正常停止被误报 FATAL、资源清理提前中断。实际停止从 exit 1 变为 exit 0。
11. 固定 Docker 配置测试端点；shell 测试路径统一斜杠；Python marker 用跨平台假条件，不可读权限测试在 Windows 明确跳过。没有宣称支持原生 npipe 沙箱。
12. 前端按现有版本范围升级审计命中的兼容依赖；新增 PostgreSQL 扩展/回退与 SQLite 回退重做验证。

## 剩余事项

- **未执行**真实模型/评测、正常质量回归/真实退化阻断、quick/full 数据准备、完整数据集下载、真实缓存 A/B、官方 scorer、远程 CI、分支保护设置。
- worker 恢复使用两条自写数据和本地桩；完整 app 启停使用空业务库。这两组证据不等于经 HTTP/CLI 发起的真实模型在途请求恢复。checkpoint 提交前崩溃仍可重试并继续占用预算，不承诺供应商 exactly-once。
- 未验证真实向量库检索与官方 scorer、旧冲突编号桥接；用户没有旧分支数据库，当前环境不需要桥接。回退删除新表数据，不是无损降级。
- 跳过的真实 API/Memory 评测、POSIX 权限及旧不可 mock 连接测试不算通过。原生 Windows Docker npipe 沙箱未验证；完整服务检查关闭 DuckDB 外部扩展下载，Excel/spatial 导入不在覆盖范围。
- 下一步需另行允许真实模型/评测，固定模型/价格、核实许可和人工审阅基线，再做真实回归、退化阻断、真实在途请求恢复、full 与缓存实验。报告模板和 submission.yaml 不填模拟结果或未经验证的身份/SHA。

---

# 前轮开发交接历史（2026-09-06，以下“未执行”是验证前状态）

## Git 与迁移

- 操作位置为当前仓库，无 worktree；开始时工作区干净。
- 已 fetch origin，创建并跟踪 codex/rhino-evalops，起点 cc7735aaeb0631e2fb771d40a8e56f2636603681。
- main 与 origin/main 均为 3d3bb7f6d1acca8caa84bb73b189fe46c30967a9。main 指针没有变更。
- origin/main 的 157 个新提交已完成本地合并，merge commit 为 e88f807e。ModelSettings.vue、Settings.vue 的普通冲突已处理；没有未解决的 Git 文本冲突。
- 用户明确确认从未启动旧分支，没有需要保留的旧分支数据库。迁移已追加为 SQLite 14/15/16、PostgreSQL 92/93/94，主线已有 SQL 保持不变；新功能的本地提交建立在该合并之后。实际数据库升级仍未验证，见 [迁移审查](migration-review.md)。
- 没有硬重置、推送、最终 Tag 或提交材料发送。

## 实现范围

复用原分支持久化评测、配对门禁、模型台账、价格、Vue 页面、Embedding 与 Wiki 缓存实现，并补充：公开数据版本/校验锁、确定性中英文适配、quick/full 配置、证据映射、真实 chunker、每题 RGB 语料隔离、检索数据跳过生成、原始文档 nDCG、答案别名/RGB 指标、提示词固定、模型与价格快照、接受输入内容指纹、持久化调用/费用预留、台账完整性失败处理、长任务租约与恢复代次、旧 worker 终态条件、JSONB 语义比较、基线兼容性、CLI 分页与 receipt、证据导出、独立中英文报告、真实缓存 A/B 脚本、PR/定时 workflow、自定义时间区间及未定价费用显示。

新增或修订的测试代码覆盖转换/采样/哈希、证据标签、官方格式导出拒绝路径、预算边界/持久化、租约写入条件、快照/指标版本兼容性、台账失败、缓存上下文和 CLI/页面契约。全部仍待执行。

## 本轮验证边界

只执行了源文件阅读、差异检查、Python AST 和 JSON 语法解析，以及当前 gofmt 能处理的 Go 文件格式整理。`git diff --check` 没有输出错误。未编译程序，未执行测试、评测、CI、模型调用或完整数据集下载。上游只读取元数据、许可说明与少量格式样本。

合并收尾另做迁移文件静态检查：SQLite 最高版本 16、PostgreSQL 最高版本 94，无撞号、无上下行缺对，origin/main 已有迁移内容未改变。合并差异检查曾显示主线 tenant_skill_install.go 原有字符串尾部空格，未改动该主线文件；新增功能差异单独检查。没有运行数据库或迁移测试。

本机 Go 1.16.15 不支持本仓库的 Go 1.26 泛型代码；三个含泛型的文件没有通过该版本 gofmt 处理。Python 环境缺少 PyYAML，本轮没有执行 YAML 解析。前端类型检查/构建、完整 Go 编译和迁移验证都尚未执行。静态检查不构成验收通过证据。

## 后续顺序

1. 迁移历史已确认，本地 merge 和追加编号已完成；先在隔离环境验证空库与主线数据库升级。
2. 使用 Go 1.26、Node 22、Python 3.11+ 执行 [运行手册](README.md) 的专项测试、前端类型检查和构建；验证空库、主线库、适用的旧分支库升级。
3. 配置固定本地模型、审阅许可与价格、准备 quick 数据和基线，执行正常回归、真实退化阻断、运行中重启恢复。
4. 执行 full 与 Embedding/Wiki 实验；填入 [报告模板](report-template.md)，仅使用真实归档结果。
5. 配置隔离 runner 和分支 required checks；作者完成实际验证后决定提交与最终 Tag，再填 submission.yaml 的身份和完整 SHA。
