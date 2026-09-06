# 云端 pilot 真实结果（2026-09-06）

本轮已跑通指定云端模型的真实检索和生成，但**没有建立正式质量基线**。首轮全部 10 个锁定条目执行了一遍：20 道不同原始题、40 条展开评测（4 纯检索、36 生成）。审阅发现评测入口把空查询传给检索，首轮链路判定失败。修复后仅补测 CMRC2018 与 DuRetrieval 各 2 条，共 4 条；这 4 条链路检查通过。没有覆盖或替换首轮结果，没有重跑全套 pilot。

本轮共 44 次评测条目执行、24 次原始题执行，去重仍为 20 道原始题。另有两次接口探测，不计入评测条目。12 个真实 run 均持久化为 succeeded，质量门禁均为 inconclusive；运行成功不代表链路或质量通过。

可提交的脱敏运行摘要与证据总清单哈希见 [真实运行 receipt](cloud-pilot-receipt-2026-09-06.json)。

## 调用、用量与费用

| 范围 | 条目执行 | 逻辑账本调用 | 供应商请求 | DeepSeek / Embedding 请求 | 峰时价格估算 CNY |
|---|---:|---:|---:|---:|---:|
| 最小接口验证 | 0 | 独立探测 2 | 2 | 1 / 1 | 0.000045 |
| 首轮 pilot | 40 | 112 | 98 | 36 / 62 | 0.117746 |
| 必要修复补测 | 4 | 8 | 14 | 2 / 12 | 0.0193802 |
| 合计 | 44 | 120，另探测 2 | 114 | 39 / 75 | **0.1371712** |

WeKnora 账本含建库/索引、查询和生成，完整导出 120 行。应用缓存命中可产生账本行而不产生供应商请求；Embedding 分批又可能一行对应多次请求，二者不能混用。全部实际供应商请求成功；评测案例 attempt 均为 1，无自动失败重试、超时或预算拒绝。修复后的 4 条是明确补测，不是隐藏重试。

DeepSeek 合计报告输入 53,184 token、输出 1,184 token，其中输入缓存命中 11,392、未命中 41,792；SiliconFlow 报告 Embedding 输入 52,010 token。供应商未报告的缓存写入 token、供应商内部重试、不可变权重版本及实际账单保留为未知，不写 0。

价格使用 2026-09-06 官方 CNY 快照：DeepSeek 峰时每百万输入未命中 ¥3、命中 ¥0.1、输出 ¥9；非峰时各减半。本轮发生在上海时区周日，非峰时对应估算 **¥0.0685856**。数据库估价保留峰时上界 **¥0.1371712**，没有篡改已保存价格。账户实际结算币种/优惠/账单不可得，两者均非实际扣款。指定 SiliconFlow 非 Pro Embedding/Rerank 当前官方明确免费；其 remote 来源、付费授权检查及调用限额仍有效。

用户确认“无累计上限，先跑通”，本机主动设置 probe ¥1 + pilot ¥12、累计 ¥13 的保护上限，未把示例预算当作授权。跨 run 分配账本目前预分配 ¥11.92（probe ¥1，pilot/修复 ¥10.92），未分配额度 ¥1.08；整笔分配不因实际低花费退款。WeKnora 12 个 run 实际预留 112 次请求、费用 ¥7.98，估算 ¥0.1371262。预分配、请求预留、价格估算、供应商账单是四种不同量。

## 链路与质量判定

- **通过**：两个账户鉴权及指定模型 ID 可用；真实 BAAI/bge-m3 返回 1024 维，代码逐向量检查；DeepSeek 原生 Chat Completions 的 thinking={"type":"disabled"}、temperature=0 由适配器发出，非思考探测和修复生成均没有 reasoning 内容。pilot 输出上限 256，接口探测 32；预算预留按 512。Rerank/Judge 均关闭。
- **首轮失败，已定位修复**：评测构造 ChatManage 只设置 Query，检索插件读取的 RewriteQuery 为空。首轮检索因此不代表正常系统表现。修复与正常会话入口一致，初始化 RewriteQuery=原题，未增加任何改写 LLM 调用。
- **补测通过**：CMRC 的 DEV_525_QUERY_1 与 DEV_402_QUERY_1，DuRetrieval 的 8cfe2e06698eb6d236279be5bdbf89bf 与 651ac2950b16b2cccc0e621059a5e193，查询 Embedding 输入字节分别为 81、89、27、32；四条 recall/MRR 均为 1。CMRC 回答包含“下雅芳河/布里斯托雅芳河”和“2008年”，与原始答案相符。人工仅抽查这两条回答与首轮对应失败，不构成整套忠实度评价。
- **日志缺陷已修复**：首轮服务继承 LOG_FORMAT=json，但该变量实际上是格式模板，日志变成字面量 json。原始日志保留，不重建不存在的响应指纹。首轮逐请求实际响应模型/指纹不可追溯；独立探测与修复请求证据完整。现在显式使用含消息字段的日志格式并在写盘前脱敏。
- **持久化与清理通过**：44 条案例均有完成状态、指标和 generation checkpoint；纯检索沿用该 checkpoint 名称，其答案为空且无 chat 请求。12 个 run 的释放标记持久化；活跃临时 KB/文档/分块均为 0，embeddings 表实际为 0。软删除历史保留，不能声称物理删除全部行。
- **inconclusive**：所有 run 缺少配对基线，且 pilot 不满足 minimum_pairs=24。保留正式阈值/配对数，没有基线候选晋升。首轮数据因实现缺陷不能用于基线；4 条修复验证也不能替代完整正式基线。
- **未测量**：LLM Judge、忠实度整套通过率、官方 scorer/排行榜、受控退化、真实在途请求恢复、Rerank A/B、full、Embedding 缓存 A/B、Wiki 缓存 A/B。

首次探测的 DeepSeek 返回 `OK.`，原探测程序因期待精确 `OK` 记为 failed；原记录保持不变。另存审阅确认接口与非思考检查通过，并取消无关的标点约束，没有追加计费重试或改动正式质量阈值。

原始 pilot 观察到应用缓存 hits=188、misses=310；空查询导致的重复命中使其不能用于性能收益结论。补测 hits=0、misses=65。DeepSeek 命中 token 是供应商实际报告，但未做配对控制，不宣称 Wiki 缓存收益。

## 模型与版本证据

请求/修复响应均为 deepseek-v4-flash，官方文档显示 DeepSeek-V4-Flash-0731，探测及两条修复生成指纹为 a26a7955944dc5c60445bff77fac9c8e。指纹是服务商响应元数据，不能视为权重哈希或不可变版本锁。BAAI/bge-m3 响应 ID 与请求一致、1024 维；SF 提供 trace_id，没有不可变权重版本。Rerank 仅核实可用并注册，未调用。

三个模型在独立租户 10000 中均为 remote，provider 分别 deepseek / siliconflow。使用独立 WeKnora 租户 API key，未复用供应商 key。供应商凭据仅保存在用户批准的 `C:/Users/Zherui/.config/weknora/evalops.env` 并由本机程序注入专用服务；项目内只有 YAML 变量引用。运行时 AES/JWT/数据库/租户凭据在忽略目录，未写入 Git。

价格与接口依据：[DeepSeek 价格](https://api-docs.deepseek.com/zh-cn/quick_start/pricing/)、[非思考模式](https://api-docs.deepseek.com/guides/thinking_mode/)、[SiliconFlow 价格](https://siliconflow.cn/pricing)、[Embedding](https://docs.siliconflow.cn/docs/api/embeddings-post)、[Rerank](https://docs.siliconflow.cn/docs/api/rerank-post)。原网页响应和哈希保存在 preparation/sources。

## 数据、许可与抽样

未改动 sources.lock.json、quick.json、full.json；所有 10 个条目均执行，未静默排除。按事先说明范围获取 14 个完整锁定源文件，共 120,091,103 字节（114.53 MiB），逐项通过原始 revision/size/hash 校验。小样本使用完整源文件后确定性抽样，并非只下载 20 道题。未获取额外语料或模型权重。

pilot/stage2/quick 实际准备数量分别为 20/80/320 原始题、40/160/640 展开条目；seed=2026，验证原始题与场景顺序前缀嵌套。pilot 独立 case_limit=2、distractors=16，其余适用参数沿用 quick。没有删除必要正例、多跳证据或 RGB 场景上下文。RGB integration-zh 的 integration:50 只提供 4 条场景上下文，counterfactual-en 的 counterfactual:53 只提供 3 条，已报告，不补造重复上下文；被选整合题的必要证据组未缺失。

CMRC 完整源有 176 道题的答案偏移与文本不符，Hotpot 有 1 道题的 supporting sentence 902 越界；抽中的 2/8/32 题均不含这些源异常。适配器保留全部原始标签并记录异常，在固定抽样之后拒绝选中异常题，不替换题或修订标签。原 full 会选中异常题，因此仍待执行，不能声称已准备完成 full。

CMRC 锁定 revision 根目录的 `LICENCE` 明确为 CC-BY-SA-4.0，单独记录核实结果而不改原锁。[许可依据](https://raw.githubusercontent.com/ymcui/cmrc2018/c0eb1b6ba219847457e6af3180da722bbeb656af/LICENCE)。RGB 为 CC-BY-NC-SA-4.0，用户确认本次非商业课题研究。DuRetrieval 数据卡仍未声明可独立核实的许可，用户明确确认使用条件并要求执行；记录为操作者接受使用、外部许可依据仍未核实，不能把授权执行等同于许可已核实。

全部成绩是 WeKnora 改造的 pooled/case corpus 端到端协议。尤其 RGB、HotpotQA 和检索子语料成绩不是官方排行榜成绩。

## 证据位置

以下均相对新 worktree `C:/Users/Zherui/Desktop/WeKnora-evalops-cloud-pilot`，大型数据、日志、数据库与密钥不提交 Git。

- `artifacts/cloud/probe-001/`：原始探测请求、响应、receipt、哈希；`probe-001-review.json` 保留独立审阅。
- `artifacts/cloud/pilot-001/`：首次 10 个 run 的 receipt、run.json、原始 CLI 日志、完整案例/阶段/指标/账本、保留的首轮日志；不含新结果替换。
- `artifacts/cloud/repair-query-001/`：两项必要补测及独立预算分配、完整证据。
- `artifacts/cloud/review/real-results.json`：跨 run 汇总、数据库预留/清理检查、修复请求实际模型/指纹行。
- `artifacts/cloud/review/pagination/`：首轮只读补充导出的原始分页；未再执行推理。
- `artifacts/cloud/review/source-and-full-inventory.json`、`preparation/nested-sampling-audit.json`：全部源文件、full 数量预估、嵌套抽样与原配置哈希。
- `artifacts/cloud/preparation/tests-3/`、`tests-query-fix-final/`、`tests-smoke-review/`：离线验证；`review/evidence-files.sha256.json` 为交付证据文件清单。

源数据范围明细：

| 锁定源文件 | 字节 |
|---|---:|
| `C-MTEB/DuRetrieval/data/corpus-00000-of-00001-19b9e924cb33e4d5.parquet` | 64,412,709 |
| `C-MTEB/DuRetrieval/data/queries-00000-of-00001-7c7edb40be6b560c.parquet` | 118,461 |
| `C-MTEB/DuRetrieval-qrels/data/dev-00000-of-00001-d3c385852a7c0c9d.parquet` | 420,443 |
| `BeIR/scifact/corpus/corpus-00000-of-00001.parquet` | 4,469,916 |
| `BeIR/scifact/queries/queries-00000-of-00001.parquet` | 64,982 |
| `BeIR/scifact-qrels/test.tsv` | 5,389 |
| `ymcui/cmrc2018/squad-style-data/cmrc2018_dev.json` | 3,299,139 |
| `hotpotqa/hotpot_qa/distractor/validation-00000-of-00001.parquet` | 27,452,575 |
| `chen700564/RGB/data/zh_refine.json` | 3,893,494 |
| `chen700564/RGB/data/zh_int.json` | 3,024,012 |
| `chen700564/RGB/data/zh_fact.json` | 320,481 |
| `chen700564/RGB/data/en_refine.json` | 7,229,738 |
| `chen700564/RGB/data/en_int.json` | 5,138,444 |
| `chen700564/RGB/data/en_fact.json` | 241,320 |
