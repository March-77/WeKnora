# Learning Graph API

Learning Graph API 操作当前认证 principal 在单个知识库中的个人学习画像。所有路径都以此为基址：

```text
/api/v1/knowledgebase/:kb_id/learning
```

请求使用现有 Bearer JWT 或允许的 full-access principal 凭据。服务端从认证上下文注入 `tenant_id` 和 `subject_id`，并校验调用者对 `kb_id` 的读取权限。任何请求体或查询参数都不接受 `tenant_id`、`subject_id`、`user_id`、最终证据权重、映射分数或 profile generation。

本文示例中的 ID 和 token 都是占位符。

## 通用约定

- `node_slug` 是目标知识库中的 Wiki page slug。
- 时间使用 RFC 3339 UTC。
- 列表使用 `limit`、`offset`；服务端会限制最大页大小。
- 对另一个 subject 的资源 ID 与不存在 ID 都返回 404，避免泄露存在性。
- `409` 表示 generation/状态版本冲突或会话已经完成；调用者应刷新 profile，而不是覆盖服务端状态。
- 所有分数仅用于解释；客户端不得回传或覆盖服务端分数。
- 当前固定使用算法 `learning-graph/v2`、映射 `wiki-page-mapping/v1` 与复述 rubric `feynman-keypoints/v1`；规则变化必须发布新版本。

典型错误：

```json
{
  "error": "learning evidence not found"
}
```

## GET `/profile`

返回图谱 overlay、算法版本与摘要。无证据的可见 Wiki 页面仍出现在 `states` 中，并明确标为 `unknown`。

```bash
curl "$BASE/api/v1/knowledgebase/$KB_ID/learning/profile" \
  -H "Authorization: Bearer $TOKEN"
```

```json
{
  "knowledge_base_id": "knowledge-base-id",
  "algorithm_version": "learning-graph/v2",
  "summary": {
    "total": 25,
    "mapped": 7,
    "unknown": 18,
    "learning": 4,
    "mastered": 2,
    "blind_spot": 1,
    "unmapped_evidence": 2,
    "average_mastery": 0.57,
    "average_confidence": 0.31
  },
  "states": [
    {
      "node_slug": "concept/vector-index",
      "mastery": 0.73,
      "confidence": 0.64,
      "status": "learning",
      "alpha": 3.7,
      "beta": 1.4,
      "evidence_count": 3,
      "algorithm_version": "learning-graph/v2",
      "profile_generation": 3,
      "state_revision": 9,
      "recomputed_at": "2026-08-22T07:58:00Z"
    }
  ],
  "updated_at": "2026-08-22T07:58:00Z"
}
```

`profile_generation` 与 `state_revision` 只用于诊断和并发控制展示，不能在写请求中提交。

## DELETE `/profile`

清空当前调用者在此知识库中的学习画像。服务端提升 generation、使旧异步任务失效，并清理或撤销证据、状态、推荐和会话。该操作不可撤销。

```bash
curl -X DELETE "$BASE/api/v1/knowledgebase/$KB_ID/learning/profile" \
  -H "Authorization: Bearer $TOKEN"
```

```json
{
  "success": true,
  "removed": {
    "knowledge_base_id": "knowledge-base-id",
    "generation": 4,
    "cleared_at": "2026-08-22T08:30:00Z",
    "deleted_evidence": 12,
    "deleted_states": 4,
    "deleted_recommendations": 5,
    "deleted_sessions": 1
  }
}
```

## GET `/evidence`

分页返回当前调用者的证据时间线。可选 `node_slug`、`limit`、`offset`，但没有 subject/user 过滤参数。

```bash
curl "$BASE/api/v1/knowledgebase/$KB_ID/learning/evidence?node_slug=concept%2Fvector-index&limit=50" \
  -H "Authorization: Bearer $TOKEN"
```

单条记录包含服务端计算字段：

```json
{
  "id": "evidence-id",
  "node_slug": "concept/vector-index",
  "evidence_type": "explanation",
  "direction": "positive",
  "weight": 1.5,
  "occurred_at": "2026-08-22T07:55:00Z",
  "source_ref": "knowledge-id|向量索引",
  "mapping_method": "source_ref",
  "mapping_score": 1,
  "mapping_version": "wiki-page-mapping/v1",
  "profile_generation": 3
}
```

## POST `/evidence`

提交允许的低权重用户事件。v1 公共入口只接受 `document_view` 与 `recommendation_open`；引用、复述评分、自评等更强信号只能由服务端工作流产生。

```bash
curl -X POST "$BASE/api/v1/knowledgebase/$KB_ID/learning/evidence" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "node_slug": "concept/vector-index",
    "evidence_type": "document_view",
    "occurred_at": "2026-08-22T07:55:00Z",
    "idempotency_key": "demo-document-view-1"
  }'
```

允许字段只有 `node_slug`、`evidence_type`、`occurred_at`、`source_ref`、`idempotency_key` 与受大小限制的 `details`。`direction`、`weight`、`mapping_score`、`tenant_id`、`subject_id` 和 `profile_generation` 都不是客户端契约；严格请求校验应返回 400，且无论如何不能影响服务端作用域或评分。

## DELETE `/evidence/:id`

删除自己的单条证据并确定性重算受影响节点。服务端先记录撤销/tombstone，再更新状态。

```bash
curl -X DELETE "$BASE/api/v1/knowledgebase/$KB_ID/learning/evidence/$EVIDENCE_ID" \
  -H "Authorization: Bearer $TOKEN"
```

成功返回更新后的节点状态或 `success=true`；重复删除和外域 ID 都返回 404，不泄露资源是否曾属于另一作用域。

## POST `/sync`

从当前调用者已有且已授权的记忆、文档亲和度或来源引用中同步证据。同步必须幂等，并报告拒识而不是强配。

```bash
curl -X POST "$BASE/api/v1/knowledgebase/$KB_ID/learning/sync" \
  -H "Authorization: Bearer $TOKEN"
```

```json
{
  "imported": 3,
  "skipped": 8,
  "unmapped": 2,
  "recomputed": 2,
  "profile": {
    "knowledge_base_id": "knowledge-base-id",
    "algorithm_version": "learning-graph/v2",
    "states": [],
    "summary": {}
  }
}
```

## POST `/recompute`

按当前算法版本和固定服务端 `as_of` 从未撤销证据重算。客户端不能指定 alpha、beta、generation 或算法版本。

```bash
curl -X POST "$BASE/api/v1/knowledgebase/$KB_ID/learning/recompute" \
  -H "Authorization: Bearer $TOKEN"
```

响应与 `GET /profile` 同形。单次重算固定服务端时钟；相同证据和相同评估时刻的结果必须确定。

## GET `/recommendations`

返回当前可见、先修满足并经过 MMR 多样化的推荐。可选 `limit`，服务端限制最大值。

```bash
curl "$BASE/api/v1/knowledgebase/$KB_ID/learning/recommendations?limit=5" \
  -H "Authorization: Bearer $TOKEN"
```

```json
{
  "data": [
    {
      "id": "recommendation-id",
      "node_slug": "concept/vector-index",
      "title": "向量索引",
      "rank": 1,
      "score": 0.61,
      "reason_codes": ["prerequisites_ready", "mastery_gap", "graph_bridge", "interest_match"],
      "prerequisite_readiness": 1,
      "mastery_gap": 0.72,
      "graph_importance": 0.81,
      "interest_affinity": 0.68,
      "difficulty_fit": 0.9,
      "novelty": 0.76,
      "explanation": "先修已就绪，且该节点能补足当前知识缺口。",
      "status": "pending",
      "algorithm_version": "learning-graph/v2"
    }
  ]
}
```

返回前会重新校验权限、节点状态与 generation；已删除或不可访问的持久化推荐不会返回。

## POST `/recommendations/:id/feedback`

记录 `start`、`later`、`not_interested` 或 `mastered`。`mastered` 只形成低权重 `self_assessment` 证据，不会直接把节点改为 mastered。

```bash
curl -X POST "$BASE/api/v1/knowledgebase/$KB_ID/learning/recommendations/$REC_ID/feedback" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"action":"later"}'
```

未知 action 返回 400；另一 subject 的推荐返回 404。

## POST `/sessions`

为一个当前可见 Wiki 节点创建最小学习会话。材料引用 Wiki/source refs，不能生成一篇无出处的新文章。

```bash
curl -X POST "$BASE/api/v1/knowledgebase/$KB_ID/learning/sessions" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"node_slug":"concept/vector-index"}'
```

响应位于 `data`，包含 `id`、`node_slug`、`node_title`、`material_excerpt`、`source_refs`、`key_points`、`prompt`、`status` 与时间。显示字段在返回前重新从当前可见 Wiki 页面解析。

## POST `/sessions/:id/complete`

一次性完成会话。有quiz时提交answers（题目ID到0起选项索引）；无quiz时提交explanation。两者不能同时提交。评分、权重、掌握度由服务端决定。

```bash
curl -X POST "$BASE/api/v1/knowledgebase/$KB_ID/learning/sessions/$SESSION_ID/complete" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"explanation":"索引先缩小候选集合，再做精排；它不保证来源本身可信。"}'
```

成功响应位于 `data`，包含更新后的 `session`、`state`、可选的单条 `evidence`（客观题证据通过GET evidence逐条查看）、`rubric`（`coverage`、命中/缺失要点、版本）和刷新后的 `recommendations`。重复完成返回 409，不能重复累计证据。

## GET `/export`

下载当前调用者在此知识库中的画像快照，包括节点状态、证据、推荐反馈、算法/映射/rubric 版本及导出时间。

```bash
curl -OJ "$BASE/api/v1/knowledgebase/$KB_ID/learning/export" \
  -H "Authorization: Bearer $TOKEN"
```

响应应设置：

```text
Content-Type: application/json
Content-Disposition: attachment; filename=learning-graph-<kb-id>.json
```

v1 导出结构包含 `exported_at`、`profile`、`states`、`evidence`、`tombstones`、`recommendations` 与 `sessions`。导出不会包含其他知识库或其他 subject；未来若增加数量上限，必须同时增加显式 `truncated` 字段，不能让不完整文件看起来像完整导出。

## 安全回归清单

- 修改 JSON 中的 `tenant_id`/`subject_id` 不会改变作用域，且请求被拒绝。
- 同租户不同用户无法 list/get/delete 对方证据。
- 同 principal 切换租户后看不到原租户画像。
- 没有 KB read 权限时所有资源都被拒绝，推荐阶段不加载或泄露页面标题。
- profile clear 后，旧 generation 的 sync/session 任务不能重新写入。
- export 不含其他 KB、其他 subject 或服务端秘密。

## v2结构化练习与导入说明

POST /sessions 响应增加可空quiz，包含version和questions（id/prompt/options/source_ref），不包含正确答案。题目来自page_metadata.learning.quiz，格式见demo/learning-pages.json。服务端保存包含答案的不可变快照；完成后才返回answer/rationale。

```json
{"answers":{"recall":0,"precision":1,"rerank":0,"click":1}}
```

缺题、多题、越界或null答案返回400；重复完成或已清除代际返回409/404。同一题目版本仅首次作答入账，整次客观题事务提交；rubric.version为authored-quiz/v1，当次复习成绩不覆盖首次证据。无quiz的feynman-keypoints/v1只度量词法覆盖，不能证明理解。

POST /sync检查记忆开关，分页导入active且未过期的记忆主题/内容映射与文档亲和度。新增memory_association类型，画像不复制私人记忆全文；mapping_candidates、runner_up_score、mapping_rejected及不确定性由服务端生成。聊天完成不会自动写学习画像。算法learning-graph/v2共同封顶所有辅助证据为0.30，客观题每条1.2。导出和推荐显示基于当前证据的状态，非旧缓存。

## 2026-09-06 边界补充

- `index` 导航页不再作为学习目标；已归档/移除来源的旧练习拒绝完成。
- 画像读取按当前证据、来源及 active 记忆重算；失效记录仍可从证据列表/导出审计。
- 证据列表不指定 `node_slug` 时包含拒识记录，前端默认展示全部证据。
- 客观题和无题库复述都通过同一事务提交会话与证据；清空使用 generation 屏障。
- 导出跨清空代际时拒绝返回混合资料；不能把这项保证解释为所有并发新增的全库快照。
- 实际HTTP权限、幂等、清空竞态检查：`python scripts/learning-graph.py live-check`，只使用专属项目和一次性演示身份。
