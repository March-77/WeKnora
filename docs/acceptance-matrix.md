# 课题三 EvalOps 验收矩阵

本次直接在当前仓库开发，没有使用 worktree。所有测试、模型实验和 CI **尚未执行**。本页列出待验证范围；旧版本“自动通过”、收益数字和全仓测试失败归因不能沿用。

当前入口：[运行手册](evalops/README.md)、[迁移审查](evalops/migration-review.md)、[报告模板](evalops/report-template.md)、[官方提交模板](../submission.yaml)。用户已确认没有旧分支数据库，迁移撞号和本地 merge 已处理；实际升级与功能测试仍待执行。

| 官方目标 | 实现与证据 | 自动验收命令 | 结论 |
|---|---|---|---|
| 一键复现 | 严格 `benchmark.yaml`、dataset/fixture SHA-256、模型/环境/价格/代码快照；统一 CLI 和 checksum manifest | `cd cli && go test ./cmd/eval -run 'TestCommittedSmokeBundlesAreValid|TestArtifactManifest'`；`./scripts/evalops-acceptance.sh` | 待验证；所有结果均未执行 |
| 资源与费用边界 | CLI/服务端一致限制 Top-K、chunk、generation tokens/temperature、judge repeats；省略值先规范化再指纹化；请求体和解码后 bundle 双重限额 | `go test ./internal/types ./internal/application/service -run 'BenchmarkConfig|EvaluationBundle'`; `cd cli && go test ./cmd/eval -run 'Defaults|Unbounded'` | 待验证；所有结果均未执行 |
| 持久化 | 四张 evaluation 表、事务建 run/case、Asynq、run/case lease、heartbeat、generation checkpoint、attempt 证据、临时 KB 租约清理 | `go test ./internal/application/repository ./internal/application/service ./internal/database` | 待验证；所有结果均未执行 |
| 四类结果 | 检索、回答、成本、延迟 case/aggregate 指标；judge 原始输出/版本/usage；P50/P95 | `go test ./internal/application/service ./internal/evalops` | 待验证；所有结果均未执行 |
| 随机误杀控制 | 绝对规则使用 candidate 全样本，相对规则只用 case_key 配对 bootstrap；固定 seed；未配对/技术失败/指标缺失/judge 不稳定为 inconclusive，不能误绿 | `go test ./internal/evalops ./internal/application/service -run 'Gate|Bootstrap|Pair|Checkpoint'` | 待验证；所有结果均未执行 |
| 回归阻断 | CLI 在写完 8 个文件后才因 fail/inconclusive policy 返回非零；JUnit 有 quality-gate failure；提交 degraded fixture | `cd cli && go test ./cmd/eval -run TestExecuteRunWritesEvidenceBeforeReturningGateFailure` | 待验证；所有结果均未执行 |
| 最差 case 与 diff | compare 返回 metric delta/gate CI、worst cases、config/model/environment/price/commit fingerprint differences；CLI/UI 显示 | `go test ./internal/application/service ./client ./cli/cmd/eval`（分模块） | 待验证；所有结果均未执行 |
| 调用台账覆盖 | chat/embed/rerank/VLM/ASR provider-neutral decorator；usage source、provider cache、request/run/case；不依赖 Langfuse | `go test -race ./internal/models/modelcall ./internal/models/embedding`；`go test -race ./internal/application/service -run 'Evaluation|ModelCall|Pair'` | 待验证；所有结果均未执行 |
| 台账 fail-open | 有界 batch queue、queue/db/invalid/missing-tenant/closed 丢弃计数、限频告警、health、shutdown drain | `go test ./internal/application/service -run ModelCallRecorder` | 待验证；所有结果均未执行 |
| 成本可见 | append-only tenant/model 价格；入队复制快照；整数 nanos；多币种不相加；DB summary/time-series/raw drill-down | `go test ./internal/application/repository ./internal/application/service ./internal/handler` | 待验证；所有结果均未执行 |
| 模型页面 | DB 聚合的调用、token、cache、错误率、P95、成本趋势与调用抽屉；run/case 回链 | `cd frontend && pnpm vue-tsc --noEmit && pnpm test && pnpm build` | 待验证；所有结果均未执行 |
| Embedding cache | tenant/provider/baseURL/model/config/purpose/version/text hash；partial batch、dedupe、order、singleflight；台账计价只使用实际 provider miss token，全命中 request/token 成本为 0 | `go test -race ./internal/models/embedding ./internal/models/modelcall` | 待验证；所有结果均未执行 |
| Wiki Prompt | `6fb85810^` 精确 legacy + 当前 split 的固定三页面渲染器；Admin API/CLI；配对交替 ChatStream；输入指纹、时间窗、prefix 数、cache token/TTFT/cost；未知即 inconclusive | `go test ./internal/evalops/wikiab ./evaldata/wiki-prompt-cache`; `cd cli && go test ./cmd/eval`; `EVALOPS_RUN_WIKI_AB=1 ./scripts/evalops-acceptance.sh` | 待验证；所有结果均未执行 |
| Tenant/RBAC | repository 全方法 tenant 条件；RunEvaluations capability；Viewer read/Admin mutate；cache/price tenant 隔离 | `go test ./internal/application/repository ./internal/router ./internal/models/embedding ./internal/models/modelcall` | 待验证；所有结果均未执行 |
| Lite/Enterprise | PostgreSQL 和 SQLite 对应迁移；cache 为每进程 TTL；相同 API/CLI | `go test ./internal/database -run SQLiteVersionedSchema` | 待验证；所有结果均未执行 |
| SDK/CLI 兼容 | 修正 legacy nested JSON；新增 durable run/case/compare contract；严格 CLI 约定与 dry-run coverage | `(cd client && go test ./...) && (cd cli && go test ./...)` | 待验证；所有结果均未执行 |
| 前端本地化 | runs/detail/case/compare/model usage；中英韩俄四套 key | `cd frontend && pnpm test` | 待验证；所有结果均未执行 |

## 本轮新增验证范围

公开数据适配、哈希/许可拒绝路径、RGB 六种噪声情景、原始证据映射、官方格式导出、持久化预算、租约终态条件、JSONB 比较、旧指标版本拒绝、无价格成本显示、自定义时间查询和大结果分页均已补充实现或测试代码，尚未执行。

统一入口 `python scripts/evalops/acceptance.py` 执行专项测试→锁定数据转换→基线回归。缓存实验用 `scripts/evalops/cache_experiment.py --execute`，旧 shell 的 Wiki 开关已由显式预算入口替代。

CI 文件包含 PR 快速回归与每周完整评测；隔离 runner、固定本地模型、基线 DB 快照和 required checks 仍需实际配置。文件落地不等于远程检查已生效。

## 人工/外部验收清单

1. 使用固定 provider、模型版本、价格和时间窗运行 smoke baseline 两次，比较两份 `manifest.json` 的结构、指纹和确定性指标。
2. 以 baseline run ID 运行 degraded 配置，确认 CI 非零并上传 artifacts，页面能定位 worst case。
3. 运行中重启 app/worker，确认过期 lease 被接管，已成功 generation 从 judge 继续，旧 attempt 可查。
4. 使用 `cache_experiment.py --execute --wiki` 使用目标供应商复跑 Wiki legacy/stable 固定三页面 A/B；确认报告中 stable `unique_prefixes=1`、legacy `unique_prefixes=3`。只有 provider-reported 数据才能写入最终命中率、cache token、TTFT 和成本结论。
5. 在多实例环境记录实例数并复跑 embedding warm index；不能把单进程模拟 cache fixture 的结果 直接外推为集群耗时收益。
