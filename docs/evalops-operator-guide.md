# EvalOps 运维与复现手册

当前入口以 [新版手册](evalops/README.md) 为准。下列旧 API 示例需要按新版增加预算；本轮所有验证均未执行。

## 1. 数据库和 worker

用户已确认没有运行过旧分支，历史撞号已解决。主线迁移不变，EvalOps 追加 SQLite 14/15/16、PostgreSQL 92/93/94；实际升级尚未测试。按 [迁移审查](evalops/migration-review.md) 和 [新版运行手册](evalops/README.md) 在隔离环境验证。升级后需核对以下表及 evaluation_budget_usage：

```text
evaluation_runs
evaluation_cases
evaluation_stages
evaluation_metric_values
model_call_ledgers
model_price_versions
```

评测任务使用现有 Redis/Asynq。运行期间应监控应用日志中的 lease/recovery 错误，以及：

```bash
curl -sS "$WEKNORA_HOST/api/v1/evaluation/model-calls/recorder" \
  -H "X-API-Key: $WEKNORA_API_KEY"
```

`status=degraded`、`dropped_queue_full` 或 `dropped_db_error` 增长表示台账证据不完整，但主请求仍可用。先排查数据库延迟/连接，再评估 recorder queue/batch 配置；普通在线流量保持异步 fail-open；带 run ID 的评测流量同步持久化，台账失败会使评测停止，避免产出不完整的费用证据。

## 2. 发布价格版本

价格是 tenant + model 的 append-only 版本。`unit_nanos` 表示每 `per_units` 单位的十亿分之一货币单位；例如 USD 0.10/百万 token 是 `100000000 / 1000000`。允许的 meter 为 `request`、`input_uncached_token`、`output_token`、`cache_read_token`、`cache_write_token`、`embedding_input_token`、`rerank_item`、`image`、`audio_second`。

```bash
curl -sS -X POST "$WEKNORA_HOST/api/v1/evaluation/model-prices" \
  -H "X-API-Key: $WEKNORA_API_KEY" \
  -H 'Content-Type: application/json' \
  --data '{
    "model_id": "MODEL_ID",
    "version": "vendor-price-2026-08-22",
    "currency": "USD",
    "rates": [
      {"meter":"input_uncached_token","unit_nanos":100000000,"per_units":1000000},
      {"meter":"output_token","unit_nanos":400000000,"per_units":1000000},
      {"meter":"cache_read_token","unit_nanos":10000000,"per_units":1000000}
    ]
  }'
```

缺少某个实际用量 meter 时 `cost_status=partial`；没有可用价格时为 `unpriced`。不要把估算金额称为供应商账单。当前接口不接受未来 `effective_from`，应在价格生效时发布；历史 call 已复制快照，不会随新版本变化。

## 3. 一条命令复现

准备 tenant 中固定的 embedding 和 chat 模型，并使用同一 commit/image。清洁 checkout 可用：

```bash
WEKNORA_HOST=http://127.0.0.1:8080/api/v1 \
WEKNORA_API_KEY='***' \
EVALOPS_EMBEDDING_MODEL_ID='<embedding-model-id>' \
EVALOPS_CHAT_MODEL_ID='<chat-model-id>' \
./scripts/evalops-acceptance.sh
```

若要从当前 checkout 构建 Compose 应用，先配置 `.env` 和模型，再加 `EVALOPS_BUILD_STACK=1`。脚本只在 benchmark 目录创建带 trap 的临时配置，不修改提交的 hash/fixture；CLI 输出到 `artifacts/evalops-smoke`。

也可以直接安装 CLI 后执行：

```bash
weknora eval run --config benchmarks/evalops-smoke/benchmark.yaml \
  --wait --output artifacts/evalops-smoke
```

成功或门禁失败都会先生成 `run.json`、`gate.json`、`cases.jsonl`、`junit.xml`、`summary.md`、`provenance.json`、`benchmark.resolved.json` 和 `manifest.json`。门禁失败随后返回非零退出码，因此 CI 应始终上传目录：

```yaml
- name: EvalOps gate
  run: weknora eval run --config benchmark.yaml --baseline "$BASELINE_RUN_ID" --wait --output artifacts/eval
- if: always()
  uses: actions/upload-artifact@v4
  with:
    name: evalops-evidence
    path: artifacts/eval
```

Benchmark 在 CLI 和服务端执行同一组资源边界校验：`topK` 为 1..1000，启用 rerank 时 `rerankTopK` 为 1..`topK`，generation `maxTokens` 为 0..32768，temperature 必须是有限的 0..2，judge `repeats` 为 1..10（省略时规范化为 1），chunk size 最大 1 MiB。超界配置会在建立 run 和产生模型费用前被拒绝；resolved config 与服务端 fingerprint 使用同一默认值。

## 4. 故意退化验收

先保存正常配置运行 ID，再执行：

```bash
EVALOPS_CONFIG=benchmark.degraded.yaml \
EVALOPS_BASELINE_RUN_ID="$BASELINE_RUN_ID" \
EVALOPS_ARTIFACT_DIR="$PWD/artifacts/evalops-degraded" \
./scripts/evalops-acceptance.sh
```

退化配置关闭 keyword、把 topK 降为 1 并提高阈值。固定模型下应触发绝对下限或配对 bootstrap 退化并使命令非零；报告的 `worst_cases` 用于定位问题。模型相关结果若未形成统计证据，应保持 `inconclusive`，不得为了“变红”降低统计要求。

## 5. 查询和排障

```bash
weknora eval list --status running
weknora eval view "$RUN_ID" --cases
weknora eval compare "$CANDIDATE_RUN_ID" --baseline "$BASELINE_RUN_ID"
weknora eval gate "$CANDIDATE_RUN_ID" --baseline "$BASELINE_RUN_ID"
weknora eval cancel "$RUN_ID"
```

Web 路径为 `/platform/evaluations`，case 页面展示 retrieval/rerank/generation/judge attempt；模型页的“使用与成本”按时间、模型、purpose、状态、cache 和 run 查询台账，可打开单次 call 的 payload-free 详情。

运行长期停在 `running` 时依次检查 Redis/worker、run lease、临时知识库索引和 provider 超时。服务重启后 recovery 会接管过期 lease；不要手工改 run 状态。需要取消时调用 API/CLI，让 worker 保留已完成 case 并清理资源。

## 6. 缓存实验

Embedding 单元测试使用模拟 provider 验证命中、失效和并发，不作为收益报告。真实前后实验使用 [新版手册](evalops/README.md) 中的 cache_experiment.py；本轮未运行，所有效果数值待实测。

Wiki A/B 固定三页面数据及渲染器位于 `evaldata/wiki-prompt-cache`。渲染器使用 revision `6fb85810^` 冻结的完整 `WikiPageModifyPrompt` 和当前 `WikiPageModifySystemPrompt`/`WikiPageModifyUserPrompt`，不会靠操作者手工拼 prompt：

```bash
go run ./evaldata/wiki-prompt-cache \
  --model "$EVALOPS_CHAT_MODEL_ID" \
  --repetitions 3 > /tmp/wiki-cache-ab.json

cd cli
go run . eval wiki-cache-ab \
  --request /tmp/wiki-cache-ab.json \
  --output ../artifacts/wiki-prompt-cache-ab.json
```

也可以在主验收脚本上显式设置 `EVALOPS_RUN_WIKI_AB=1`；由于默认会产生 18 次真实 ChatStream 调用和费用，脚本不会隐式启用。报告自带输入 SHA-256 指纹、model、价格版本/币种、开始/结束时间、总调用数、逐 case/轮次原始 cache token/TTFT/latency/cost、以及每个变体的唯一前缀数量。stable 应为 1 个共享前缀，legacy 应随三页面形成 3 个前缀。只有 provider 明确报告 hit/miss 时才给出命中率差，否则结论保持 `inconclusive`。

代码内 fake provider 验证 stable 相对 legacy 的已报告命中率差为 100pp；这仅证明统计与报告链路。没有真实 provider 凭据时，真实命中率、TTFT 和成本收益保持“待复跑/不确定”，不能引用 fake 数值。

## 7. 回滚

应用回滚不需要改写历史 run 或价格。数据库 down migration 会删除本课题表，因此只有在明确接受丢失 EvalOps 历史时才能执行；常规应用回滚应保留表。Embedding cache 是进程内数据，重启自然清空。若要停用评测入口，可撤销 API Key 的 `run_evaluations` capability，而不是删除证据。
