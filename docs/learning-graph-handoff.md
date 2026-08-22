# Learning Graph 交接文档

更新时间：2026-08-22
交接范围：课题四 Learning Graph v1

## 1. 当前结论

Learning Graph 的 v1 工程范围已经完成，当前没有发现会阻塞专项工程验收的已知 P0/P1 代码缺陷。后端、前端、双数据库迁移、算法评测、固定夹具、API、演示手册和验收文档均已实现；最终实现提交上的一键验收已通过。

尚未完成的工作主要分为三类：

1. 必须由真实参与者或主办方输入才能完成的参赛材料；
2. 上生产前建议补齐的观测、灰度、真实环境 E2E 和容量验证；
3. 一个与 Learning Graph 无关、但会导致全仓 `go test ./...` 不全绿的既有 Feishu Wiki 测试问题。

固定 synthetic/curated fixture 只能证明工程实现和回归稳定性，不能代替真实学习效果研究。

## 2. Git 与交付基线

| 项目 | 值 |
| --- | --- |
| 独立 worktree | `/Users/zhangzherui/Desktop/WeKnora-rhino-learning-graph` |
| 分支 | `codex/rhino-learning-graph` |
| 开发基线 | `412dcc41c662c9b45698959e0c3c37db5b8dc9d3` |
| Learning Graph 实现提交 | `a6d58fafbfb47c8f48e77744392a6e5c16a2a47d` |
| 算法版本 | `learning-graph/v1` |
| PostgreSQL migration | `000085_learning_graph` |
| SQLite migration | `000012_learning_graph` |

所有 Learning Graph 开发与测试均在上述独立 worktree 中完成。原始 `main` 工作区没有被本任务提交或改写。

## 3. 已交付能力

### 3.1 后端与数据

- 六类持久化对象：profile、node state、evidence、tombstone、recommendation、session；
- PostgreSQL 与 SQLite 独立版本迁移及 up/down 往返测试；
- `tenant_id + subject_id + knowledge_base_id` 统一作用域；
- caller tenant 固化，避免共享知识库 guard 改写 tenant 后读取到错误个人空间；
- 严格 JSON 请求解码，拒绝伪造 tenant、subject、weight、mapping score 和 generation；
- 证据幂等、删除重算、profile generation 与 tombstone 防复活；
- 完整画像导出和清除。

### 3.2 算法与学习闭环

- `direct_node → source_ref → title_exact → lexical → unmapped` 保守映射；
- 带衰减和置信度的 Beta 后验掌握度；
- 浏览/推荐点击等被动弱证据聚合封顶，不能单独进入 mastered；
- Wiki metadata 先修约束、环检测、权限/归档/屏蔽过滤；
- 六因子 Next Best Node 与 MMR 多样化；
- 可审计 reason code、组成分和固定 tie-break；
- `feynman-keypoints/v1` 确定性费曼检查；
- 会话完成、推荐反馈、状态重算和下一推荐闭环。

### 3.3 前端与可访问性

- 复用现有 Wiki 图谱，没有新建第二套拓扑；
- unknown、learning、mastered、blind spot 四态使用颜色、纹理、图形/文字等多重编码；
- 学习画像摘要、节点后验、证据时间线、映射来源、推荐解释和反馈；
- 三分钟学习会话与费曼检查；
- 同步、重算、证据删除、画像导出与清除；
- Learning API 不可用时保留普通 Wiki 图谱；
- 中文、英文、韩文和俄文文案及键盘/ARIA 支持。

### 3.4 评测与文档

- 生产算法直接驱动的 `cmd/learning-graph-eval`；
- 100 条五层映射 fixture、40 条校准 fixture、12 条证据序列和先修图；
- 六套 JSON Schema、数据卡、结果 provenance 契约；
- API 文档、验收矩阵、演示 runbook 和 submission 示例；
- CI 增加 PostgreSQL 16 migration 路径；
- `make learning-graph-acceptance` 一键工程验收。

## 4. 已完成验证

在实现提交 `a6d58fafbfb47c8f48e77744392a6e5c16a2a47d` 上完成并通过：

- `make learning-graph-acceptance`；
- PostgreSQL 16 fresh up、latest down 1、up 1，即 `0 → 85 → 84 → 85`；
- SQLite 最新 migration 12 与存量升级测试；
- Lite `sqlite_fts5` 构建；
- Learning Graph 后端、repository、scope、handler、router 和 migration 测试；
- Go vet（排除需要独立外部环境的 docreader）；
- 前端 404 项测试、i18n、类型检查和生产构建；
- 文档链接、59 篇文档/143 个链接、61 个 Mermaid 图和 VitePress 构建；
- evaluator 全部硬门禁。

离线固定夹具结果：

| 指标 | 结果 | 解释边界 |
| --- | --- | --- |
| Mapping cases | 100 | 五层各 20 条 |
| Accepted / correct | 60 / 60 | synthetic/curated |
| Precision / Recall | 1.0 / 1.0 | 仅固定回归集 |
| Rejection rate | 0.40 | 40 条预期拒识 |
| Unmappable rejection accuracy | 1.0 | 仅固定回归集 |
| Evidence sequences | 12/12 | 固定 `as_of` |
| Recommendation hard violations | 0 | fixture 中的权限、先修、归档、屏蔽和环 |

不要把上述数值写成“真实用户学习效果”或“线上准确率”。

## 5. 未解决问题与下一步

### 5.1 参赛冻结前必须完成

| 优先级 | 项目 | 当前状态 | 建议负责人 | 完成标准 |
| --- | --- | --- | --- | --- |
| P0-外部 | 官方提交 schema | 等待主办方通知 | 项目负责人 | 用官方 schema 生成 `submission.yaml`，校验仓库 URL、tag 与完整 SHA |
| P0-材料 | 最终 tag 与发布归档 | 未冻结 | Release owner | 创建不可变 tag；归档同一提交上的验收日志、fixture SHA256 和环境信息 |
| P0-材料 | 六分钟无剪辑演示 | 仅有 runbook，尚未录制 | Demo owner | 按 `demo/runbook.md` 录制、复核无敏感信息，并保存视频 SHA256 |
| P0-研究 | 真实掌握度校准 | 未开展 | Research owner | 预注册保留题口径，报告 Brier/ECE、分桶曲线、基线、效应量和局限 |
| P0-研究 | 8～12 人小规模体验 | 未开展 | Research owner | 合规招募/同意，完成交叉设计并报告完成率、耗时、接受率和置信区间 |
| P0-研究 | 推荐接受率 | 未采集 | Product/Research | 冻结曝光、接受、去重和观察窗口径后采集；不得用 fixture 替代 |

这里的 P0 表示“对获奖级最终提交不可缺”，不是当前代码存在 P0 故障。

### 5.2 上生产前建议补齐

| 优先级 | 项目 | 发现 | 建议动作 | 完成标准 |
| --- | --- | --- | --- | --- |
| P1 | 运行时可观测性 | 当前主要是错误日志；文档要求的映射拒识、重算耗时、过滤原因、generation 拒绝和删除失败尚无完整运行时指标 | 接入仓库现有 metrics/trace 体系，标签只用版本、类型和散列标识 | Dashboard、告警和隐私审查完成，压测能看到关键 SLI |
| P1 | 真实环境 E2E | 自动化覆盖服务/契约和纯前端逻辑，但没有浏览器驱动的双租户真实 Wiki 全链路 | 增加 Playwright 或现有 E2E 框架用例 | 两租户隔离、sync、session、删除、clear 和 fallback 在 CI 环境通过 |
| P1 | 容量与延迟 | v1 export 完整且不截断，sync/recompute 是同步路径；尚未给出大画像容量数据 | 以 1k/10k/100k evidence 和大 Wiki 做基准，确定分页、异步化和超时策略 | P95/P99、数据库负载、内存上限和恢复策略有可复跑报告 |
| P1 | 灰度与紧急关闭 | 文档有操作步骤，但没有 Learning Graph 专用 feature flag/kill switch | 增加 tenant/KB 级灰度开关，保留导出/删除能力 | 写路径可独立关闭，读/导出/删除仍可用，回滚演练通过 |
| P2 | 前端按需加载 | `LearningGraphPanel.vue` 被 `WikiBrowser.vue` 静态引入；生产构建仍有大 chunk 警告 | 将面板/检查弹窗异步加载并复核首屏指标 | Wiki 普通图谱首屏无回归，Learning 面板首次打开可接受 |
| P2 | 跨语言真实映射集 | 固定技术 fixture 较规整，不能覆盖线上 alias、口语和跨语言噪声 | 在合规前提下建立独立真实标注集和数据卡 | 分层 P/R/拒识率及错误分析可复现 |

### 5.3 已知的全仓基线问题

以下问题可稳定复现，但不属于本分支修改范围：

```bash
go test ./internal/datasource/connector/feishu/wiki \
  -run TestFetchAll_LogsSummaryWithSkipBreakdown -count=1
```

`TestFetchAll_LogsSummaryWithSkipBreakdown` 期望日志包含 `stream summary`、`discovered=3` 等字段，测试捕获到的内容却只有重复的 `json`，因此失败。Learning Graph 没有修改该 package；专项验收目标也没有通过跳过 Learning Graph 测试来规避失败。

建议单独修复 logger test sink/formatter 契约，再恢复以 `go test ./...` 作为全仓绿色信号。不要为了消除红灯删除断言或把该测试加入忽略列表。

## 6. 原始工作区未跟踪素材

原始 `main` 工作区仍有用户已有的未跟踪素材，它们不在 Learning Graph 独立 worktree，也没有被本任务提交：

- `docs/rhino-2026/`（四课题方案 Markdown、draw.io 和 PNG 架构图）；
- `WeKnora 开源实战课题.docx`；
- `WeKnora_腾讯犀牛鸟_课题实战流程指引_2026.docx`。

这些文件属于原始工作区的用户素材。合并或发布前应由负责人决定哪些允许进入公开仓库、是否包含第三方/主办方材料，以及是否需要只保留课题四相关资产。不要在原始 `main` 工作区直接执行不经审阅的 `git add -A`。

## 7. 推荐推进顺序

1. 将本分支推送到远端并让 App CI 在最终交接提交上跑绿，保存完整日志；
2. 单独修复 Feishu Wiki 基线测试，使全仓 `go test ./...` 恢复绿色；
3. 补 Learning Graph 运行时指标、灰度开关和双租户浏览器 E2E；
4. 完成容量基准，决定 sync/recompute/export 的生产上限和异步策略；
5. 用合成演示租户按 runbook 预演并录制无剪辑视频；
6. 完成真实研究，严格区分工程 fixture 与真实效果报告；
7. 收到官方 schema 后生成最终提交文件，冻结 tag、SHA、视频和验收 artifacts。

## 8. 常用入口与命令

文档入口：

- 产品与工程契约：`docs/learning-graph.md`；
- API：`docs/api/learning-graph.md`；
- 验收矩阵：`docs/acceptance-matrix.md`；
- 演示：`demo/runbook.md`；
- fixture 与 evaluator：`benchmarks/learning-graph/README.md`；
- 数据边界：`benchmarks/learning-graph/DATA_CARD.md`。

验证命令：

```bash
make learning-graph-test
make learning-graph-eval
make learning-graph-docs-check
make learning-graph-demo-check
make learning-graph-acceptance
```

PostgreSQL stock image 运行 migration 测试时，DSN 需要使用仓库支持的可选 embedding migration 跳过参数：

```text
options=-c app.skip_embedding=true
```

部署时不能把“应用进程已启动”视为“迁移成功”。必须检查 `schema_migrations`，并确认 `/api/v1/system/info` 的 `db_migration_error` 为空。

## 9. 合并检查清单

- [ ] PR 只包含目标分支预期文件，没有误带原始工作区用户素材；
- [ ] `git status --short` 为空；
- [ ] App CI 和 PostgreSQL migration 测试通过；
- [ ] `make learning-graph-acceptance` 日志已作为 CI/Release artifact 保存；
- [ ] full-repo Feishu 基线失败已修复或在 PR 中明确、可复现地标注；
- [ ] 真实研究、synthetic fixture 和演示数据在文案中严格区分；
- [ ] 最终 tag、完整 SHA、submission 文件和录屏 checksum 一致；
- [ ] 临时 token、演示导出、数据库和本地 env 文件已删除。
