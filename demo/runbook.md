# EvalOps 6 分钟演示 Runbook

## 演示前

- 固定 commit/image、tenant、embedding/chat/judge 模型与价格版本；准备正常 baseline run ID。
- 预热浏览器登录态，打开 `/platform/evaluations` 和模型“使用与成本”页。
- 保留 `artifacts/evalops-smoke`、`artifacts/evalops-degraded`；不要在屏幕或命令历史展示 API Key。
- 真实 Wiki A/B 若 provider 不报告 cache，讲解结论应是 `inconclusive`，不要切换到 fake 数字冒充线上结果。

## 0:00–1:00 一键复现

执行 `./scripts/evalops-acceptance.sh`。指出 CLI 在联网前校验 YAML/hash，页面出现 queued/running run；打开详情展示 dataset/fixture/config/model/commit/image/seed/price 指纹。

## 1:00–2:00 case 和四类结果

打开一个 case，沿 retrieval → rerank（启用时）→ generation → judge 查看 attempt、输入摘要、输出、usage 和耗时。回到 run 页展示检索/回答、成本、延迟四类聚合及区间。

## 2:00–3:00 故意退化门禁

运行 `benchmark.degraded.yaml` 并传 baseline。命令先打印 artifacts 路径，随后非零；打开 `junit.xml` 的 quality-gate failure、compare 页的 delta/置信区间/worst case 和 fingerprint difference。强调 execution `succeeded` 与 gate `fail` 独立。

## 3:00–4:00 成本台账

在模型页按该 run 和时间窗过滤，展示调用量、token、cache hit、错误率、P95、分币种 nanos 成本。打开单次 call，回链 run/case/request。访问 recorder health，说明 dropped counter 为证据完整性告警而不是在线请求故障。

## 4:00–5:00 Embedding cache

展示 `go test -race ./internal/models/embedding` 的 warm-index acceptance：完全相同输入第二轮 provider 调用减少 100%；改 1 条文本只 miss 1 条；改模型全部 miss。明确这是 wrapper fixture 的确定性调用数，不宣称生产 wall-clock 一定同比下降。

## 5:00–6:00 Wiki Prompt A/B 与恢复

预先用 `go run ./evaldata/wiki-prompt-cache --model "$MODEL_ID" >/tmp/wiki-cache-ab.json` 生成固定三页面请求，再运行 `weknora eval wiki-cache-ab --request /tmp/wiki-cache-ab.json --output artifacts/wiki-cache-ab.json`。展示 stable `unique_prefixes=1`、legacy `unique_prefixes=3`，以及原始 JSON 的输入指纹、模型/时间窗、cache read token、命中率、TTFT、费用或 `inconclusive`。最后说明 worker lease heartbeat、generation checkpoint 和临时 KB lease：重启后恢复，不丢已完成 stage/case，取消仍保留证据。

## 失败路径备用

- provider 超时：展示 stage error code/raw bounded error、run attempt 和 recorder error call；换用预先保存的真实 artifacts 继续。
- 台账 DB 暂时失败：展示主请求仍返回、health 变 degraded 和 dropped DB counter。
- Wiki cache 未报告：以 `inconclusive` 收尾，并展示 harness 不会把低延迟伪装成命中。
