# 课题三 EvalOps 验收矩阵

基线为分支创建前 commit `412dcc41`。下表中的自动化命令均在独立 worktree `WeKnora-rhino-evalops`、分支 `codex/rhino-evalops` 执行。真实 provider 效果项没有凭据时明确标记为外部复跑，自动化 fake 只验证实现和证据链。

| 官方目标 | 实现与证据 | 自动验收命令 | 结论 |
|---|---|---|---|
| 一键复现 | 严格 `benchmark.yaml`、dataset/fixture SHA-256、模型/环境/价格/代码快照；统一 CLI 和 checksum manifest | `cd cli && go test ./cmd/eval -run 'TestCommittedSmokeBundlesAreValid|TestArtifactManifest'`；`./scripts/evalops-acceptance.sh` | 配置和产物结构自动通过；真实模型数值需目标 tenant 复跑 |
| 资源与费用边界 | CLI/服务端一致限制 Top-K、chunk、generation tokens/temperature、judge repeats；省略值先规范化再指纹化；请求体和解码后 bundle 双重限额 | `go test ./internal/types ./internal/application/service -run 'BenchmarkConfig|EvaluationBundle'`; `cd cli && go test ./cmd/eval -run 'Defaults|Unbounded'` | 自动通过；超界请求在创建 run 和调用模型前失败 |
| 持久化 | 四张 evaluation 表、事务建 run/case、Asynq、run/case lease、heartbeat、generation checkpoint、attempt 证据、临时 KB 租约清理 | `go test ./internal/application/repository ./internal/application/service ./internal/database` | 自动通过；恢复路径保留 stage/case 错误 |
| 四类结果 | 检索、回答、成本、延迟 case/aggregate 指标；judge 原始输出/版本/usage；P50/P95 | `go test ./internal/application/service ./internal/evalops` | 自动通过 |
| 随机误杀控制 | 绝对规则使用 candidate 全样本，相对规则只用 case_key 配对 bootstrap；固定 seed；未配对/技术失败/指标缺失/judge 不稳定为 inconclusive，不能误绿 | `go test ./internal/evalops ./internal/application/service -run 'Gate|Bootstrap|Pair|Checkpoint'` | 自动通过 |
| 回归阻断 | CLI 在写完 8 个文件后才因 fail/inconclusive policy 返回非零；JUnit 有 quality-gate failure；提交 degraded fixture | `cd cli && go test ./cmd/eval -run TestExecuteRunWritesEvidenceBeforeReturningGateFailure` | 自动通过；真实红门禁用固定模型 + baseline 复跑 |
| 最差 case 与 diff | compare 返回 metric delta/gate CI、worst cases、config/model/environment/price/commit fingerprint differences；CLI/UI 显示 | `go test ./internal/application/service ./client ./cli/cmd/eval`（分模块） | 自动通过 |
| 调用台账覆盖 | chat/embed/rerank/VLM/ASR provider-neutral decorator；usage source、provider cache、request/run/case；不依赖 Langfuse | `go test -race ./internal/models/modelcall ./internal/models/embedding`；`go test -race ./internal/application/service -run 'Evaluation|ModelCall|Pair'` | 自动通过 |
| 台账 fail-open | 有界 batch queue、queue/db/invalid/missing-tenant/closed 丢弃计数、限频告警、health、shutdown drain | `go test ./internal/application/service -run ModelCallRecorder` | 自动通过 |
| 成本可见 | append-only tenant/model 价格；入队复制快照；整数 nanos；多币种不相加；DB summary/time-series/raw drill-down | `go test ./internal/application/repository ./internal/application/service ./internal/handler` | 自动通过；金额是估算而非账单 |
| 模型页面 | DB 聚合的调用、token、cache、错误率、P95、成本趋势与调用抽屉；run/case 回链 | `cd frontend && pnpm vue-tsc --noEmit && pnpm test && pnpm build` | 自动通过；浏览器视觉检查见 runbook |
| Embedding cache | tenant/provider/baseURL/model/config/purpose/version/text hash；partial batch、dedupe、order、singleflight；台账计价只使用实际 provider miss token，全命中 request/token 成本为 0 | `go test -race ./internal/models/embedding ./internal/models/modelcall` | 自动通过；fixture warm provider 调用下降 100%，内容/模型变化 miss |
| Wiki Prompt | `6fb85810^` 精确 legacy + 当前 split 的固定三页面渲染器；Admin API/CLI；配对交替 ChatStream；输入指纹、时间窗、prefix 数、cache token/TTFT/cost；未知即 inconclusive | `go test ./internal/evalops/wikiab ./evaldata/wiki-prompt-cache`; `cd cli && go test ./cmd/eval`; `EVALOPS_RUN_WIKI_AB=1 ./scripts/evalops-acceptance.sh` | 渲染/报告/API/CLI 与 fake 证据链自动通过；真实 provider ≥30pp 目标待凭据复跑，不虚构 |
| Tenant/RBAC | repository 全方法 tenant 条件；RunEvaluations capability；Viewer read/Admin mutate；cache/price tenant 隔离 | `go test ./internal/application/repository ./internal/router ./internal/models/embedding ./internal/models/modelcall` | 自动通过 |
| Lite/Enterprise | PostgreSQL 和 SQLite 对应迁移；cache 为每进程 TTL；相同 API/CLI | `go test ./internal/database -run SQLiteVersionedSchema` | 自动通过；多副本 cache 命中按实例解释 |
| SDK/CLI 兼容 | 修正 legacy nested JSON；新增 durable run/case/compare contract；严格 CLI 约定与 dry-run coverage | `(cd client && go test ./...) && (cd cli && go test ./...)` | 自动通过 |
| 前端本地化 | runs/detail/case/compare/model usage；中英韩俄四套 key | `cd frontend && pnpm test` | 自动通过 |

## 完整回归基线说明

改动前根模块 `go test ./...` 唯一已知失败是：

```text
internal/datasource/connector/feishu/wiki/TestFetchAll_LogsSummaryWithSkipBreakdown
```

原因是测试观察到重复 `"json"` 日志，与 EvalOps 无关；验收时同时给出目标包全部通过和根模块“仍仅该基线失败”的输出，不能把既有失败算作本课题回归，也不能隐藏它。

## 人工/外部验收清单

1. 使用固定 provider、模型版本、价格和时间窗运行 smoke baseline 两次，比较两份 `manifest.json` 的结构、指纹和确定性指标。
2. 以 baseline run ID 运行 degraded 配置，确认 CI 非零并上传 artifacts，页面能定位 worst case。
3. 运行中重启 app/worker，确认过期 lease 被接管，已成功 generation 从 judge 继续，旧 attempt 可查。
4. 设置 `EVALOPS_RUN_WIKI_AB=1` 使用目标供应商复跑 Wiki legacy/stable 固定三页面 A/B；确认报告中 stable `unique_prefixes=1`、legacy `unique_prefixes=3`。只有 provider-reported 数据才能写入最终命中率、cache token、TTFT 和成本结论。
5. 在多实例环境记录实例数并复跑 embedding warm index；不要把单进程 cache fixture 的 100% 直接外推为集群耗时收益。
