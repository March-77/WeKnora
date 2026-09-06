# 第二阶段 160 条真实云端结果（2026-09-06）

**第二阶段真实链路通过；质量仍为 inconclusive，未建立正式基线。** 用户在审阅下一步的160条范围与¥40阶段保护上限后明确指示“开始执行”。本轮只运行第二阶段一次，未运行640条、Rerank、Judge、恢复、退化或缓存实验。

10个锁定条目全部完成：80道原始题、160条展开评测，其中16条纯检索、144条真实生成。运行时间为2026-09-06 19:07:14–19:11:19（Asia/Shanghai），约245秒。没有新增下载，没有更换模型、数据集、seed、抽样、指标协议或正式阈值。

## 请求、用量与预算

| 项目 | 第二阶段 | 含此前pilot/必要补测/接口验证的累计 |
|---|---:|---:|
| 评测执行条目 | 160 | 204（去重原始题80道） |
| 供应商请求 | 643 | 757 |
| 其中Chat / Embedding | 144 / 499 | 183 / 574 |
| 峰时价格保守估算CNY | **0.470378** | **0.6075492** |
| 周日非峰时价格估算CNY | 0.235189 | 0.3037746 |
| 供应商实际账单 | 未取得 | 未取得 |

本轮436行逻辑调用账本：144行chat、292行embedding。多次Embedding子批请求与缓存命中使“逻辑调用行数”和“供应商请求数”不同。全部436行outcome=success，160个案例attempt=1；失败、自动重试、超时、预算拒绝均未发生。供应商内部重试不可得，不写0。

DeepSeek报告输入197,607 token、输出4,749 token；输入缓存命中56,960、未命中140,647。SiliconFlow报告Embedding输入353,603 token。352行usage_source=reported；84行应用缓存调用为estimated且不发供应商请求，并非供应商漏报。没有将未知价或缺失用量当成免费或0。指定SF非Pro模型沿用当日官方明确免费价格、remote来源、siliconflow provider和调用限额。

应用缓存hits=748、misses=2,797。这是正常执行中的观察值，没有做配对缓存实验，不据此宣称延迟/费用收益。缓存写入token及实际账单仍未知。案例端到端延迟p50=750ms，p95（nearest rank）=1277ms，最大1813ms；这些案例延迟不含建库，建库已经计入总时长、供应商请求与账本。

已将同一个campaign的累计保护上限从¥13增至¥53，增加stage2 ¥40；13笔旧分配一字未改，授权旧快照及SQLite备份留存。第二阶段10个run提交前共分配¥34.02，阶段未分配额度¥5.98；累计已分配¥45.94、未分配¥7.06。数据库实际请求预留643次、费用¥30.24。整笔预算分配、逐请求预留、实际用量估价、供应商账单严格区分，不因低实际费用清零或退款。quick未加入有效阶段授权。

## 实测指标与审阅

下表是锁定协议的原始聚合指标，保留原值；不是官方排行榜结果，也不是已审核基线。RGB recall的分母沿用锁定正例集合，场景只选其中部分上下文，反事实场景还故意提供假证据，不能将这些recall直接解释为普通检索任务效果。

| 条目 | 展开数 | Recall | MRR | RGB原始准确率 | 峰时估价CNY |
|---|---:|---:|---:|---:|---:|
| cmrc2018-zh | 8 | 1.0000 | 1.0000 | — | 0.0984954 |
| duretrieval-zh | 8 | 0.9821 | 1.0000 | — | 0.0000000 |
| hotpotqa-en | 8 | 0.8750 | 1.0000 | — | 0.0453128 |
| rgb-counterfactual-en | 8 | 0.0000 | 0.0000 | 0.0000 | 0.0092620 |
| rgb-counterfactual-zh | 8 | 0.0000 | 0.0000 | 0.6250 | 0.0101036 |
| rgb-integration-en | 8 | 0.2370 | 0.7917 | 0.8750 | 0.0245814 |
| rgb-integration-zh | 8 | 0.1649 | 1.0000 | 0.7500 | 0.0180426 |
| rgb-noise-en | 48 | 0.3703 | 0.8073 | 0.9167 | 0.1724094 |
| rgb-noise-zh | 48 | 0.3683 | 0.7951 | 0.7708 | 0.0921708 |
| scifact-en | 8 | 0.9250 | 0.8333 | — | 0.0000000 |

10个run全部succeeded、门禁全部inconclusive。没有配对基线，min_paired_cases仍为24；没有降低阈值或自动创建/晋升baseline.candidate。链路通过不等于质量通过。

有限人工抽查材料覆盖每条目首题，并补看中英文反事实末题，共12条（10生成、2纯检索），保存在review/manual-review-material.json。CMRC雅芳河题和Hotpot国防部长题回答了预期信息；英文反事实样本则服从假证据，回答Dominic Thiem而非Andy Murray，另一题回答Germany而非France。报告不将“成功调用”或“有引用”视为忠实度/正确性通过，LLM Judge和整套忠实度仍未测。

审阅发现必须在正式基线接受前处理的指标/源限制：

1. **数值子串误判**：rgb-counterfactual-zh，counterfactual:7:noise=0，正确答案2.3%、输出12.3%，rgb.and-or.v1用Contains命中子串，原始score=1。这是明确的评分假阳性。
2. **引用ID污染分数**：同条目counterfactual:79，正确答案10、正文输出64，却因`<kb ...>`引用ID包含10而score=1。保存的score未改。
3. **反事实标签无区别**：counterfactual:82原始fake_answer和正确答案均为詹姆斯·卡梅隆。它不是有效的答案替换扰动，保留锁定源并单独标记，未换题。
4. **答案字符串指标的解释限制**：所有生成条目的answer_em聚合值为0；其中136条答案含引用标记，现有EM/F1直接对完整输出计分，加上解释性句子会压低字符串分数。不能从EM=0推断144题均答错，也不能擅自去引用后覆盖原指标。

新增只读review_quality.py输出诊断标记（不输出替代分数）：数值子串1条、仅引用命中1条、反事实标签与金答案相同1条、含引用的EM解释限制136条。该审阅不是LLM Judge，不改原数据/原答案/原指标。修正评分语义需要明确版本与兼容性审阅，不能在锁定协议下静默改变结果。因此当前**暂不接受正式质量基线，也不自动扩大到640条**。

## 模型、数据与持久化证据

账号GET /models重新鉴权成功；deepseek-v4-flash、BAAI/bge-m3、BAAI/bge-reranker-v2-m3均可用。这两次只读查询单列，不计入643次推理请求。

144条DeepSeek响应均为deepseek-v4-flash，fingerprint均为a26a7955944dc5c60445bff77fac9c8e，usage_reported=true、reasoning_present=false。499条Embedding响应均为BAAI/bge-m3、usage_reported=true；实际向量经过1024维严格校验。配置thinking=false映射官方thinking={"type":"disabled"}，temperature=0、max_tokens=256，seed=2026；服务商不提供确定性seed或不可变权重保证。Rerank/Judge未调用。

仍使用当日[DeepSeek官方价格](https://api-docs.deepseek.com/zh-cn/quick_start/pricing/)与[SiliconFlow官方价格](https://siliconflow.cn/pricing)快照。公开模型别名/文档版本不是权重锁；请求/响应ID、指纹与快照单独保存。阶段全部沿用已验证修复服务源码a236f9c90e7a996f4963088251fd511f83202837及相同二进制哈希，未换版或重启。

全部10个数据bundle哈希复核通过，80题/160条包含pilot对应20题/40场景。沿用256 distractors和quick适用参数，不额外下载115MiB锁定源之外的内容。RGB选中场景有4条可用上下文不足目标5条：counterfactual-en:53=3条、counterfactual-zh:44=3条、integration-zh:50=4条、noise-zh:107（noise=0）=4条。未复制/补造上下文；完整记录位于summary.json。CMRC/Hotpot选中8题仍不含此前已发现的源标注异常。

许可状态沿用前轮：CMRC锁定LICENCE已核实CC-BY-SA-4.0；RGB本次非商业用途由用户确认；DuRetrieval用户接受本次使用，但独立许可依据仍未核实。没有把操作者同意执行写成外部许可已核实。

160条均有完成状态、阶段输出、指标和generation checkpoint；16条纯检索沿用该checkpoint名称但没有chat调用。10个run释放标记齐全；活跃临时KB/文档/分块与向量表行数均为0，软删除历史保留。没有做在途恢复或旧worker拒写实验，也不承诺供应商exactly-once。

## 证据与后续

新worktree：`C:/Users/Zherui/Desktop/WeKnora-evalops-cloud-pilot`，分支codex/rhino-evalops-cloud-pilot。仅本地提交，不推送/Tag/CI，原两个工作区保持不变。

- `artifacts/cloud/stage2-001/`：10个run receipt、CLI原始日志、完整分页案例、阶段、指标和436行账本，每个evidence目录有哈希清单。
- `artifacts/cloud/stage2-001/review/summary.json`：数量、token/cache、延迟、预算、清理与所有源限制。
- `review/server.log`、`review/model-responses.json`：本阶段服务日志及643次响应模型记录；未覆盖前轮日志。
- `quality-review.json`、`review/manual-review-material.json`：只读质量标记与有限人工抽查材料。
- `artifacts/cloud/stage2-preparation/`：授权前后快照、旧分配备份与校验、数据/二进制预审、执行日志、22项离线Python测试。
- [脱敏阶段receipt](stage2-receipt-2026-09-06.json)：run ID与证据总清单哈希，实际费用和供应商账单分列。

本轮未修改服务实现与锁定指标，未重跑已完成样本。下一步先审阅指标污染和反事实源问题的处理方式，保留v1原分数并明确兼容性边界；之后才启用quick的640条范围/预算。full源标注异常、DuRetrieval独立许可依据、配对/退化/恢复、Rerank及缓存预算接入继续待办。报告模板和submission.yaml未填模拟结果或未核实信息。
