# EvalOps 评估能力

EvalOps 用版本化 benchmark 回答“模型、检索、分块或 Prompt 改动是否造成质量回归”，同时保留成本和延迟证据。运行、case、stage、指标和失败原因均持久化；服务重启后 worker 通过租约恢复，不再依赖进程内 map 或裸 goroutine。

## 使用入口

推荐本地与 CI 共用 CLI：

```bash
weknora eval run --config benchmark.yaml --wait --output artifacts/eval
```

Web 入口为 `/platform/evaluations`，可查看 run 列表、运行详情、case/stage、基线对比和质量门禁；模型设置页的“使用与成本”展示 DB 台账聚合及单次调用钻取。

旧的 `POST/GET /api/v1/evaluation` 仍兼容内置 Parquet 数据集，但现在只是 durable EvalOps 的适配器。新集成应使用 `/api/v1/evaluation/runs`。

## 持久化运行

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| POST | `/api/v1/evaluation/runs` | Admin / `run_evaluations` | 创建版本化运行 |
| GET | `/api/v1/evaluation/runs` | Viewer | 按状态分页列出运行 |
| GET | `/api/v1/evaluation/runs/:id` | Viewer | 快照、进度、聚合指标和 gate |
| GET | `/api/v1/evaluation/runs/:id/cases` | Viewer | case 分页/筛选 |
| GET | `/api/v1/evaluation/runs/:id/cases/:caseId` | Viewer | stage、case 指标、模型调用 |
| POST | `/api/v1/evaluation/runs/:id/cancel` | Admin | 请求取消并保留证据 |
| GET | `/api/v1/evaluation/compare?baseline=…&candidate=…` | Viewer | delta、bootstrap gate、最差 case、指纹差异 |

运行固定数据集/fixture SHA-256、完整非密钥配置、模型/环境/价格快照、prompt/parser 版本、随机种子、commit 和镜像 digest。执行状态与 gate 状态独立：执行可 `succeeded`，质量仍可 `fail` 或 `inconclusive`。

后台使用 Asynq `evaluation` 队列。run/case 原子领取并续租；每次 stage attempt 独立保存。生成检查点只有在确定性 case 指标完整落库后才成功，因此崩溃可从 generation 继续 judge，或在检查点前幂等重放。临时知识库带资源租约，完成或过期后清理。

## 指标和门禁

- 检索：Precision、Recall、Hit Rate、MRR、MAP、NDCG@3/10、上下文覆盖率。
- 回答：BLEU-1/2/4、ROUGE-1/2/L；可选固定 prompt/model/version 的 correctness、faithfulness、relevance judge。
- 成本：token、cache read/write、embedding/rerank 次数和运行时价格快照金额。
- 延迟：总耗时与 retrieval/rerank/generation/judge stage，聚合 P50/P95。

门禁先判断绝对 min/max，再按 `case_key` 与 baseline 配对做固定 seed bootstrap。只有置信区间支持超过 `maxRegression` 的退化才失败；样本不足、缺值或 judge 多次评分不稳定返回 `inconclusive`。

仓库提供 `benchmarks/evalops-smoke/benchmark.yaml` 和故意退化的 `benchmark.degraded.yaml`。CLI 即使门禁失败也先写 JSON、JSONL、JUnit、Markdown、provenance、resolved config 和 checksum manifest，然后返回非零退出码，CI 可用 `if: always()` 上传证据。

## 模型调用与价格

chat/embed/rerank/VLM/ASR 的 provider-neutral wrapper 异步写 `model_call_ledgers`，不依赖 Langfuse。台账不保存 prompt 明文，区分 `usage_source=reported/estimated/unknown` 和 provider cache `hit/miss/unsupported/unreported`。价格为 tenant/model 的 append-only 版本，调用入队时复制快照并以整数 nanos 计算；多币种不会相加。

模型页数据来自 `/evaluation/model-calls/summary`、`timeseries`、raw `model-calls`、`recorder` health 和 `/evaluation/model-prices`。

## 缓存实验

Embedding cache 按 tenant、provider、base URL 指纹、模型/维度、purpose、归一化版本和文本 hash 隔离，支持 batch partial hit、去重、原序合并与 singleflight。它是每进程有界 TTL cache，多副本结果需按实例解释。

Wiki Prompt 把稳定 system/shared context 放前、可变页面/请求放后。仓库提供精确 legacy/current 固定三页面渲染器、Admin API 和 `weknora eval wiki-cache-ab`；同一 ChatStream 路径按 case/轮次交替 A/B，报告输入指纹、模型/时间窗、唯一前缀数、provider-reported cache token/status、TTFT、延迟和价格成本。provider 不报告 cache 时结论是 `inconclusive`。

更多信息见仓库中的 `docs/evalops-architecture.md`、`docs/evalops-operator-guide.md` 和 `docs/acceptance-matrix.md`。
