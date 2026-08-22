# Learning Graph：证据化掌握度与引导学习

Learning Graph 在现有 Wiki 页面图之上叠加个人学习状态。它不另造概念本体，也不让大模型直接给用户打一个“掌握分”；系统把可追溯的学习证据映射到稳定的 Wiki page slug，以版本化的 Beta 后验计算掌握度和置信度，再在权限与先修约束下给出可解释的下一知识点推荐。

> 本文描述 Learning Graph v1 的产品与工程契约。量化目标是验收门槛，不代表尚未运行的实验结果。实际离线结果见 `benchmarks/learning-graph/results/`；目录为空时表示还没有可发布的真实结果。

## 1. 架构与边界

```mermaid
flowchart LR
    AUTH["认证上下文<br/>tenant + principal"] --> SCOPE["服务端学习作用域"]
    WIKI["Wiki pages<br/>slug / source_refs / links / metadata"] --> MAP["证据映射器"]
    MEM["长期记忆与文档亲和度"] --> MAP
    QUIZ["结构化检查题 / 费曼复述 / 用户反馈"] --> MAP
    MAP --> EV[("learning_evidence")]
    EV --> CALC["Beta 重算器<br/>衰减 + 算法版本"]
    CALC --> STATE[("learning_node_states")]
    WIKI --> REC["候选与先修/权限过滤"]
    STATE --> REC
    REC --> MMR["Next Best Node + MMR"]
    MMR --> RECS[("learning_recommendations")]
    STATE --> API["Learning API"]
    EV --> API
    RECS --> API
    API --> UI["Wiki 图谱 overlay / 学习会话 / 我的学习画像"]
    DEL["删除证据 / 清空画像"] --> TOMB["tombstone + generation"]
    TOMB --> EV
    TOMB --> CALC
```

v1 的知识节点就是现有 Wiki page。节点身份为 `(knowledge_base_id, slug)`，标题、目录或页面内容变化不会改变学习身份；slug 重命名必须由 Wiki 的既有重命名流程同步处理。Learning Graph 不负责：

- 自动构建一套独立概念本体；
- 用浏览次数或 LLM 主观判断直接宣称“已掌握”；
- 绕过知识库 RBAC 展示不可访问节点；
- 诊断教育能力或给出高风险教育结论。

## 2. 数据流

一次完整闭环如下：

1. 路由校验调用者可读目标知识库，并从认证上下文解析 `tenant_id` 与 principal 的稳定 `subject_id`。客户端不能提交或覆盖这些字段。
2. `sync` 收集已授权来源中的记忆、文档亲和度或结构化学习事件。
3. 映射器按固定优先级把证据映射到 Wiki slug；不确定时拒识，绝不让 LLM 强配。
4. 证据以幂等来源键写入；随后按固定 `as_of` 时刻重算节点的 `alpha`、`beta`、`mastery`、`confidence` 与状态。
5. 推荐器只从当前可见、未归档、未屏蔽且先修条件满足的页面产生候选。
6. 乘法基础分表达“值得学”，MMR 抑制同一分支重复；服务端保存组成项与理由代码。
7. 用户完成短学习会话后写入结构化结果，节点状态和下一推荐重新计算。
8. 删除证据会撤销其贡献并确定性重算；清空画像提升 profile generation，使清空前启动的异步任务无法复活旧数据。

## 3. 作用域与数据模型

所有个人学习表都必须包含 `tenant_id + subject_id`。`subject_id` 使用认证 principal 的稳定存储标识，支持 Web 用户、IM 用户、Embed 访客及外部 API principal；它不是请求参数。

核心持久化对象：

| 对象 | 作用 | 必须保留的可解释字段 |
| --- | --- | --- |
| `learning_profiles` | 当前 subject 的画像代际与设置 | `tenant_id`、`subject_id`、`generation`、算法版本、更新时间 |
| `learning_evidence` | 一条不可变或可撤销的证据 | node slug、类型、方向、原始权重、发生时间、来源、映射方法/分数/版本、generation、撤销状态 |
| `learning_evidence_tombstones` | 阻止删除内容被旧任务重建 | scope、来源指纹或证据 ID、删除 generation、时间 |
| `learning_node_states` | 证据聚合后的节点快照 | alpha/beta、mastery/confidence、状态、证据数、as_of、算法版本、generation |
| `learning_recommendations` | 可审计的候选与反馈 | 组成分、基础总分、MMR 后名次、理由代码、算法版本、输入状态版本、反馈 |
| `learning_sessions` | 一次最小学习会话 | 推荐节点、材料来源、题目/rubric 版本、状态、开始/完成时间 |

生产 schema 由 PostgreSQL 与 SQLite 两套版本化迁移维护。Go 生成 UUID；不要依赖 SQLite 的数据库默认 UUID。JSON 在 PostgreSQL 使用 JSONB，在 SQLite 使用 TEXT/JSON 编码。

## 4. 证据映射优先级

映射是保守的、可拒识的分层决策：

1. **`direct_node`**：调用方给出 `node_slug` 时，先在当前已授权 Wiki 页面集合中验证；不存在或无权限就拒识，不能把 slug 当成授权证明。
2. **`source_ref`**：来源中的 knowledge ID 与页面 `source_refs` 精确相交；多个页面命中时仅允许唯一 summary 页面，否则拒识。
3. **`title_exact`**：规范化后的输入文本与页面标题或 alias 唯一精确匹配。规范化只做大小写、Unicode 和安全标点处理，不把相关词当同义词。
4. **`lexical`**：在调用者有权查看的同一知识库页面中做词法候选；v1 要求第一名至少 `0.80`，并比第二名领先至少 `0.05`。
5. **`unmapped`**：无候选、低于阈值、并列歧义或候选无权限时保留为未归类证据，不猜测节点。

一条映射至少记录 `method`、`score`、`runner_up_score`、`mapping_version` 与原始来源标识。重新映射必须生成新版本或显式撤销旧映射，不能静默覆盖审计信息。

离线标注集位于 `benchmarks/learning-graph/fixtures/mapping-cases.jsonl`。其中 `source_ref_exact` 与 `title_alias_exact` 是评测分层名，分别对应持久化方法 `source_ref` 与 `title_exact`；它们不是额外的线上枚举。夹具是合成/整理的回归数据，不是真实用户数据；必须同时报告 Precision、Recall 和拒识率，避免“全部拒识”获得虚高 Precision。

## 5. 掌握度、衰减与状态

每条证据先按发生时间衰减：

```text
age_days = max(0, as_of - occurred_at)
effective_weight = raw_weight × exp(-ln(2) × age_days / half_life_days)
```

再聚合为 Beta 后验：

```text
alpha = 1 + Σ positive_effective_weight
beta  = 1 + Σ negative_effective_weight
mastery = alpha / (alpha + beta)
confidence = 1 - exp(-(alpha + beta - 2) / k)
```

`1,1` 是无信息先验。`k`、各证据半衰期、权重上限和状态阈值属于 `algorithm_version`，升级时必须可重算，不能只改代码后继续使用旧快照。

证据原则：

| 证据 | 方向 | 约束 |
| --- | --- | --- |
| 浏览/点击 | 极弱正向 | 按节点和时间窗口封顶，永远不能单独达到 mastered |
| 多次检索并引用 | 弱正向 | 来源必须可回溯；重复事件需幂等 |
| 结构化题正确 | 强正向 | 保存题目版本、确定答案与评分明细 |
| 错题/主动表示不理解 | 强负向 | 不可被同一次浏览抵消 |
| 费曼式解释 | 中强正向或负向 | v1 直接对可追溯要点做确定性覆盖计算，最终权重由服务端版本化规则计算 |
| “已掌握”自报 | 弱正向 | 不能直接将节点变绿 |

状态同时看均值和置信度：无有效证据或置信度不足为 `unknown`；有证据但未同时达到掌握度/置信度门槛为 `learning`；二者同时达到版本化门槛才为 `mastered`。关键负证据或阻塞多个候选的节点可标记 `blind_spot`，但必须携带明确理由。

所有重算都接收固定 `as_of`。在同一个 `as_of` 下，证据顺序不能影响结果；删除一条证据后的结果必须与从未写入该证据一致。未来时间戳按零年龄处理，非法权重、NaN 与 Inf 直接拒绝。

## 6. Wiki 先修 metadata 契约

先修关系放在 Wiki page 现有的 `page_metadata` 中，不另建隐藏图：

```json
{
  "learning": {
    "schema_version": 1,
    "prerequisites": ["concept/vector", "concept/cosine-similarity"],
    "difficulty": 3,
    "estimated_minutes": 12,
    "tags": ["retrieval", "indexing"],
    "key_points": ["近邻索引缩小候选集合", "近似检索需要权衡召回与延迟"]
  }
}
```

约束：

- `prerequisites` 只能引用同一知识库内的稳定 slug；缺失、归档、无权限或自引用均视为未就绪并产生可诊断 reason code。
- `difficulty` 为 1～5 的整数；缺失时使用中性值，不允许请求端覆盖。
- `key_points` 最多保留 5 条可由页面内容核验的作者要点；缺失时学习会话从 summary 退化提取，不调用在线模型凭空补写。
- 写入/同步时检测自环；推荐阶段使用有界 DFS 检测环。发现环时相关节点不参与推荐，并记录 `prerequisite_cycle`，不能靠截断把它当成满足。
- 一个先修节点只有达到算法版本定义的 readiness 门槛才算满足；“看过”不等于满足。
- metadata 的未知字段由 Wiki 原样保留；不认识的 `schema_version` 会把该节点排除出推荐，而不是降级成“无先修”后猜测。

## 7. Next Best Node 与 MMR

候选生成顺序严格固定：

1. 验证 KB 访问权限；
2. 排除归档、软删除、用户屏蔽和不可访问页面；
3. 验证所有先修条件与环；
4. 计算组成项；
5. 做 MMR 多样化；
6. 生成模板化解释并保存输入状态版本。

v1 基础分：

```text
base_score = prerequisite_readiness
           × (1 - mastery)
           × graph_importance
           × interest_affinity
           × difficulty_fit
           × novelty
```

所有分量规范到 `[0,1]`；缺失信号使用文档化的中性值，不能变成 0 把所有候选清空。乘法使硬短板真实生效，但最终还必须再次执行显式硬约束检查。

从剩余候选逐个选择：

```text
mmr(c) = λ × normalized_base_score(c)
       - (1 - λ) × max_similarity(c, already_selected)
```

默认 λ 属于算法版本配置；回归夹具使用固定值和 slug 字典序作为同分 tie-break，保证离线结果确定。相似度优先来自图邻域/标签，不能为了 MMR 调用不稳定的在线 LLM。

推荐解释由理由代码和数值组成，例如：

```json
{
  "reason_codes": ["prerequisites_ready", "mastery_gap", "graph_bridge", "interest_match"],
  "components": {
    "prerequisite_readiness": 1,
    "mastery_gap": 0.72,
    "graph_importance": 0.81,
    "interest_affinity": 0.68,
    "difficulty_fit": 0.9,
    "novelty": 0.76
  }
}
```

自然语言只是这些事实的渲染，不能添加未被组成项支持的理由。持久化推荐在返回前重新校验权限、节点删除/屏蔽和 profile generation；过期快照不可复活。

## 8. 费曼复述 rubric

v1 采用可复现的 `feynman-keypoints/v1`，不让 LLM 直接给掌握分：

1. 页面可在 `page_metadata.learning.key_points` 提供最多 5 个作者要点；缺失时从 Wiki summary 的可追溯句子提取，最后才退化为标题。
2. 服务端规范化复述与要点。完整包含规范化要点即命中；否则按中英文 token overlap 计算，覆盖率至少 `0.45` 才命中该要点。
3. `coverage = matched_key_points / all_key_points`。结果保存 `coverage`、`matched_key_points`、`missing_key_points` 与 `version`，不保存模型隐藏推理。
4. `coverage >= 0.6` 产生正向 explanation 证据，权重为 `0.6 + 0.6 × coverage`；否则产生负向证据，权重为 `0.5 + 0.8 × (1 - coverage)`。两者半衰期均为 120 天，且仍受全局单条权重上限保护。
5. 空要点、少于 8 个字符的复述、重复完成或无法解析的输入不重复产生证据。

这是“用自己的话覆盖关键知识”的确定性费曼检查，而不是对表达风格、教育能力或人格的判断。未来若升级为因果关系、例子迁移、边界误区等多维 rubric，必须发布新版本与独立校准，不能用新规则静默重算旧解释。

## 9. 隐私、删除和 tombstone

- 所有查询从一个统一 scoped repository 起步，至少过滤 `tenant_id + subject_id`；目标 KB 另做 RBAC 校验。
- 请求 DTO 不包含 `tenant_id`、`subject_id`、`user_id`、最终 `weight`、`mapping_score` 或 `profile_generation`。
- 同租户另一用户和同用户另一租户都看不到画像；猜测他人 evidence ID 与不存在 ID 返回相同 404。
- `GET export` 只导出当前作用域，v1 不设数量上限并完整导出；未来若加入上限，必须同步增加明确的 `truncated` 标志。
- `DELETE evidence/:id` 先写 tombstone/撤销标记，再在同一事务或可恢复流程中重算受影响节点。
- `DELETE profile` 提升 generation，清除/撤销状态、推荐和会话，并保留最小 tombstone。清空前领取的异步任务携带旧 generation，提交时必须被拒绝。
- 日志与指标只记录计数、类型、延迟和散列标识，不记录复述正文、导出内容或真实用户数据。

## 10. API 概览

基址：`/api/v1/knowledgebase/:kb_id/learning`。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/profile` | 获取当前调用者的图谱 overlay 和摘要 |
| DELETE | `/profile` | 清空当前调用者在该 KB 的学习画像 |
| GET | `/evidence` | 分页查看自己的证据时间线 |
| POST | `/evidence` | 提交允许的用户/结构化事件；权重和映射由服务端计算 |
| DELETE | `/evidence/:id` | 删除自己的单条证据并重算 |
| POST | `/sync` | 从已有授权信号幂等同步证据 |
| POST | `/recompute` | 按当前算法版本确定性重算 |
| GET | `/recommendations` | 获取已过滤、可解释的下一节点 |
| POST | `/recommendations/:id/feedback` | `start`、`later`、`not_interested` 或弱自报反馈 |
| POST | `/sessions` | 从推荐创建短学习会话 |
| POST | `/sessions/:id/complete` | 提交结构化答案/rubric 输入并更新状态 |
| GET | `/export` | 导出当前调用者在该 KB 的完整画像 JSON |

详细请求、响应和错误语义见 [`docs/api/learning-graph.md`](api/learning-graph.md)。

## 11. 运维、迁移与回滚

### 启动前检查

1. 先执行 PostgreSQL 或 SQLite 对应迁移，检查 `schema_migrations` 为期望版本且 `dirty=false`。
2. 应用自动迁移失败只会记录警告并继续启动；必须检查 `/api/v1/system/info` 的 `db_migration_error` 为空。
3. 执行 `make learning-graph-acceptance`；真实研究项可以是 pending，但自动化硬门禁不得跳过。
4. 确认 Wiki pages 已生成，且 `page_metadata.learning` 通过契约校验。

### 日常观测

至少按算法版本监控：映射接受/拒识/歧义计数、重算耗时、推荐候选过滤原因、先修环、旧 generation 写入拒绝数、删除失败数。不要把用户正文放进指标标签。

### 算法升级

新版本先以 shadow/offline 模式跑固定 fixture；发布后按 subject/KB 分批重算。每个状态和推荐都保留算法版本，重算幂等且可继续。升级期间读路径可以返回旧版本并标记 stale，但不能混合两个版本的 alpha/beta。

### 回滚

- **代码回滚**：先停止新版本重算 worker，再回滚应用；旧版本只读取它认识的算法版本。
- **算法回滚**：切回先前版本并从原始、未撤销证据重算，不直接复制旧快照。
- **schema 回滚**：仅在确认没有新版本写入后执行最新一版 down migration；先导出/备份个人画像。PostgreSQL 和 SQLite 分别验证 down/up 往返。
- **紧急关闭**：停止 sync、会话完成和推荐写路径，保留只读导出/删除能力。隐私删除不能因为功能关闭而失效。

## 12. 验证与限制

```bash
make learning-graph-test
make learning-graph-eval
make learning-graph-docs-check
make learning-graph-demo-check
make learning-graph-acceptance
```

固定夹具验证工程正确性，不代表真实学习效果。Brier/ECE 改善、推荐接受率及用户实验结果只有在按 `benchmarks/learning-graph/DATA_CARD.md` 采集真实且合规的数据后才能写入报告。小样本研究只报告效应量和置信区间，不宣称普遍显著。

当前实现状态、已知问题、参赛冻结事项和生产化建议见 [`docs/learning-graph-handoff.md`](learning-graph-handoff.md)。
