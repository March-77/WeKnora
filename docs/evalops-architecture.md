# EvalOps 实施架构

课题三已经从进程内评测升级为 tenant 隔离、队列驱动、结果可恢复且成本可追溯的 EvalOps 控制面。CLI、CI、Web UI 和 Go SDK 共用同一套 API 与持久化结果，不存在第二套“CI 专用”执行逻辑。

![EvalOps 实施架构](rhino-2026/assets/evalops-implementation.png)

可编辑源文件是 [`rhino-2026/assets/evalops-implementation.drawio`](rhino-2026/assets/evalops-implementation.drawio)，内嵌源数据的 PNG 是 [`rhino-2026/assets/evalops-implementation.drawio.png`](rhino-2026/assets/evalops-implementation.drawio.png)。

## 运行与恢复模型

`evaluation_runs` 的执行状态为 `queued → preparing/running → succeeded/failed`，取消使用 `cancelling → cancelled`；质量门禁是独立的 `not_evaluated/pass/fail/inconclusive`，因此“任务成功但质量退化”不会被误写成执行失败。

创建运行时，服务端在一个事务内写入 run 和全部 case，再向现有 Asynq 的 `evaluation` 队列发送带稳定 Task ID 的任务。worker 通过 tenant、owner 和到期时间原子领取 run/case，并每 30 秒续租；失去租约会取消当前模型调用。重启恢复扫描过期 run 租约并重新入队，过期临时知识库由资源租约扫描清理。

每个 case 的 stage 使用 `(tenant, run, case, stage_name, attempt)` 保存所有尝试。生成 stage 只有在 15 个确定性 case 指标全部幂等落库后才成为可恢复检查点；检查点包含生成答案和 judge 所需的检索上下文。恢复时可从已成功 generation 继续 judge；若崩溃发生在检查点之前，会安全重放整个 case，并保留旧 attempt 的失败证据。

## 可复现快照

运行固定保存以下非密钥证据：

- 数据集 SHA-256、fixture SHA-256、规范化配置和配置指纹；
- embedding/generation/rerank/judge 模型的 ID、类型、provider 和非密钥参数摘要；
- prompt/parser/config 版本、随机种子、Go/OS/架构、commit SHA 和镜像 digest；
- 运行开始时的模型价格快照，以及每次模型调用入队时复制的价格版本；
- case 输入、stage 输入摘要/输出/usage/耗时、错误码与失败原因。

配置指纹不序列化 credential 或 API Key。CLI 在发请求前校验数据和 fixture hash，并拒绝绝对路径、符号链接和逃逸 benchmark 目录的相对路径。

## 四类指标与门禁

检索指标包括 precision、recall、Hit Rate、MRR、MAP、NDCG@3/10、context coverage；回答指标包括 BLEU-1/2/4、ROUGE-1/2/L，以及可选 judge 的 correctness/faithfulness/relevance/overall；延迟包含 case 总耗时和各 stage 的观测时长、聚合 P50/P95；成本来自模型调用台账中的 token、embedding/rerank 条目、cache read/write、次数和整数 nanos 金额。

judge 固定 prompt/model/version，保存有界原始 JSON 和 provider usage；多次评分跨度超过 0.25 时该指标值为空并标记不稳定。聚合均值使用固定随机种子的 bootstrap 区间。绝对门禁始终使用 candidate 的全部可用 case，只有相对回归按 `case_key` 使用配对交集；置信区间支持超过 `maxRegression` 的退化才失败。未配对、case 技术失败、指标缺失、样本不足或不稳定 judge 返回 `inconclusive`，不能因缺少样本而误绿。

## 模型调用台账

chat、embedding、rerank、VLM、ASR 都在 provider-neutral 工厂装饰器层记录，因而不依赖 Langfuse 是否启用或采样。台账不存 prompt/文档明文，只保存 tenant/request/run/case/session、用途、模型指纹、输入计数、token/cache、延迟、错误分类、价格快照和成本。

普通在线请求的 record 是 fail-open 的有界异步批量队列。评测 run 的台账同步落库，失败通过共享 evidence 状态中止评测；调用前的预算原子预留跨重启保留。队列满或数据库写失败不会阻断在线请求，但会增加丢弃计数、记录限频告警，并通过 `/api/v1/evaluation/model-calls/recorder` 暴露 `ok/degraded` 健康状态。shutdown 会在截止时间内 drain。

用量来源严格区分 `reported/estimated/unknown`；provider cache 区分 `hit/miss/unsupported/unreported`。只有已知 cache 状态进入命中率分母。多币种窗口返回 `cost_by_currency_nanos`，不会把不同币种相加成一个虚假总额。

## 两类缓存

Embedding cache 位于 provider wrapper 外层，key 包含 active tenant、provider、base URL 指纹、模型、维度/truncate/语义配置、purpose、归一化版本和精确文本 hash。批量调用只发送去重后的 miss，按原顺序合并；per-key promise 防止并发击穿。外层逻辑调用台账保留 hit/miss，但计价 token 只取实际送出的 miss 批次，全命中不计 provider request/token 费用。cache 不持久化明文，默认是每进程有界 TTL cache，因此多副本部署的命中率按副本独立计算。

Wiki 稳定方案把 system rules 和共享上下文置于前缀，将页面/请求可变数据置后。`evaldata/wiki-prompt-cache` 用冻结的 `6fb85810^` legacy 模板与当前 split 模板渲染同一三页面集；Admin API 和 `weknora eval wiki-cache-ab` 调用 `internal/evalops/wikiab`，对两个变体使用同一 `ChatStream` 路径及按 case/轮次交替的顺序。原始报告记录输入指纹、模型/时间窗、唯一前缀数、provider-reported cache token/status、TTFT、总延迟和同一价格版本的费用。provider 不报告 cache 时结论必须是 `inconclusive`。

## 数据与安全边界

所有 repository 方法显式接收 tenant ID，并把 tenant 条件用于读取、更新、冲突检查、恢复和价格解析。run/case/model-call 查询均受 `run_evaluations` API Key capability 和 Viewer/Admin RBAC 保护。临时知识库属于运行 tenant，并在成功、失败、取消和过期清理路径中释放。
