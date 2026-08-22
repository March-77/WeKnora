# EvalOps API

[返回目录](./README.md)

所有端点位于 `/api/v1/evaluation`，需要 tenant 身份；API Key 必须有 `run_evaluations` capability。Viewer 可读取，Admin 才能创建、取消或发布价格。

## 运行

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/runs` | 创建 durable run，返回 202 |
| GET | `/runs?status=&limit=&offset=` | 分页列出 run 和真实总数 |
| GET | `/runs/:id` | run、aggregate metrics、gate、progress |
| GET | `/runs/:id/cases?status=&classification=&q=&limit=&offset=` | case 分页筛选 |
| GET | `/runs/:id/cases/:caseId` | case、stage attempts、case metrics、model calls |
| POST | `/runs/:id/cancel` | 请求取消 |
| GET | `/compare?baseline_run_id=&candidate_run_id=` | 指标 delta、gate CI、worst cases、指纹差异 |
| POST | `/experiments/wiki-prompt-cache` | 用保存的 chat 模型执行固定页面 legacy/stable Prompt Cache A/B（Admin） |

创建体是：

```json
{
  "config": {"version":1,"name":"smoke","knowledge_base":{"embedding_ref":"…"},"generation":{"model_ref":"…"},"retrieval":{"top_k":5},"metrics":["mrr"]},
  "dataset_cases": [{"case_key":"q1","question":"…","expected_answer":"…","relevant_passage_ids":["p1"]}],
  "fixtures": [{"id":"p1","content":"…","metadata":{}}],
  "dataset_hash": "64-hex-sha256",
  "fixture_hash": "64-hex-sha256",
  "baseline_run_id": "optional-run-id"
}
```

推荐由 `weknora eval run --config benchmark.yaml` 构造请求。execution `status` 是 `queued/preparing/running/cancelling/cancelled/succeeded/failed`；独立 `gate_status` 是 `not_evaluated/pass/fail/inconclusive`。

## Wiki Prompt Cache A/B

使用仓库渲染器生成严格 JSON，再通过 `weknora eval wiki-cache-ab --request ... --output ...` 调用。请求最多 25 个 case、10 轮、4 MiB，至少 2 个 case/2 轮；服务会产生 `case × repetition × 2` 次真实模型调用，因此仅 Admin 可执行。

```json
{
  "model_id": "saved-chat-model-id",
  "system_rules": "stable system prompt",
  "shared_context": "byte-identical shared prefix",
  "repetitions": 3,
  "temperature": 0,
  "seed": 2026,
  "max_tokens": 768,
  "cases": [
    {"case_key":"page-a","legacy_rendered_prompt":"...","page_local":"..."},
    {"case_key":"page-b","legacy_rendered_prompt":"...","page_local":"..."}
  ]
}
```

响应包含输入指纹、模型、时间窗、价格版本/币种、总调用数、逐 case/轮次的 prefix hash、cache token、命中状态、TTFT、总延迟和费用，以及变体聚合。provider 未报告 cache 时 `conclusion=inconclusive`，不会用延迟推断命中。

## 模型调用台账

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/model-calls/summary` | 调用、错误、token、已知 cache 命中率、P95、分币种成本、by-model |
| GET | `/model-calls/timeseries?bucket=hour\|day` | DB 聚合时间序列 |
| GET | `/model-calls` | payload-free 原始调用分页 |
| GET | `/model-calls/recorder` | 异步 recorder queue/drop/error 健康 |

通用过滤参数为 `start_time/end_time`（RFC3339）、`model`、`provider`、`purpose`、`status`、`cache_status`、`run_id`、`request_id`、`limit/offset`。cache 命中率只使用 provider 明确报告的 `hit/miss`；`unsupported/unreported` 不进入分母。多币种 summary 的标量 cost 为 `null`，使用 `cost_by_currency_nanos`。

## 价格版本

`POST /model-prices` 发布当前生效的 append-only 版本，`GET /model-prices?model_id=…` 列出历史版本：

```json
{
  "model_id":"model-id",
  "version":"vendor-2026-08-22",
  "currency":"USD",
  "rates":[
    {"meter":"input_uncached_token","unit_nanos":100000000,"per_units":1000000},
    {"meter":"output_token","unit_nanos":400000000,"per_units":1000000}
  ]
}
```

meter 支持 `request`、`input_uncached_token`、`output_token`、`cache_read_token`、`cache_write_token`、`embedding_input_token`、`rerank_item`、`image`、`audio_second`。金额是基于调用时快照的估算，不是 provider 账单。

## Legacy 兼容

`POST /evaluation` 和 `GET /evaluation?task_id=…` 保留旧 Parquet 数据集及旧响应形状，但执行已适配到 durable run/queue/repository，不再使用进程内任务 map。新客户端应使用 `/runs`。
