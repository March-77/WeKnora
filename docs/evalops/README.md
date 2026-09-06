# 课题三开发与复现入口

最新执行：[第二阶段160条真实结果](real-results-2026-09-06-stage2.md)、[验证记录](validation-2026-09-06-stage2.md)。链路通过；质量指标发现误判，仍inconclusive，未扩大640条。

前轮历史：[云端 pilot 真实结果](real-results-2026-09-06-cloud-pilot.md)、[pilot验证与预算](validation-2026-09-06-cloud-pilot.md)。首轮缺陷与4条修复补测保留为历史；当前状态以第二阶段报告为准。

本轮状态：新 worktree 已完成 Windows/Linux 离线专项、前后端编译、临时数据库升级/回退重做、带本地推理桩的 Redis worker 跨进程恢复，以及无外网完整服务的启动/重启/退出检查。详见 [续轮验证记录](validation-2026-09-06-phase2.md)、[首轮历史记录](validation-2026-09-06.md) 和 [开发状态](development-status.md)。真实模型、评测和 CI 未执行，不能宣称质量门禁或课题验收通过。迁移编号为 SQLite 14/15/16、PostgreSQL 92/93/94，范围见 [迁移审查](migration-review.md)。

## 入口和依赖

从仓库根目录执行。需要 Go **1.26.x**（含匹配的 gofmt）、C/C++ 工具链、Node 22、Python 3.11+、PostgreSQL/pgvector 或 SQLite/Lite、可用的队列后端。依照仓库安装说明启动后端和前端；为隔离评测租户创建固定模型 ID，固定模型权重 digest/厂商版本和端点。不要使用 `latest` 模型标签。动态厂商别名即使 seed 相同也不保证逐字相同，应在报告中标明。

只安装本地适配依赖（不会下载数据或调用模型）：

```bash
python -m pip install -r scripts/evalops/requirements.txt
npm ci --prefix frontend
```

独立的离线测试入口（本轮 Windows/Linux 最终五组通过，跳过项和所用工具链配置见验证记录）：

```bash
python scripts/evalops/suite.py test
```

它顺序执行 Python 转换/完整性测试、Go 后端持久化/缓存/指标/handler/恢复调度测试、独立 client 和 CLI 测试、前端 EvalOps 测试，保存每项原始日志与退出码。不隐式发起公开模型请求。

可选集成检查只接受 loopback 地址：设置 `EVALOPS_TEST_POSTGRES_DSN` 后，数据库测试在独立随机库中验证迁移；另设 `EVALOPS_TEST_POSTGRES_EMBEDDING=true` 覆盖 vector/pg_search/pg_trgm。设置 `EVALOPS_TEST_REDIS_ADDR` 后，worker 测试使用独立 UUID 队列、临时 SQLite 和本地推理桩验证崩溃恢复。应使用本轮专用临时服务，测试不迁移 PostgreSQL 管理库，也不清空 Redis 全库。未设置开关时明确跳过。

## 数据下载与固定配置

[sources.lock.json](../../benchmarks/public/sources.lock.json) 固定 revision、下载地址、字节数及 SHA256 或 Git blob SHA1。HF LFS 对象直接使用上游 SHA256，普通 Git 文件使用 `SHA1("blob <size>\0" + bytes)` 校验；下载后再记录统一 SHA256。临时下载验证后才改名，缓存命中也重新验哈希。没有 `--download` 不联网；损坏缓存不会被静默覆盖。

```bash
python scripts/evalops/suite.py prepare --profile quick --download \
  --dataset scifact-en --output artifacts/datasets/quick \
  --embedding <固定embedding模型ID> --generation <固定chat模型ID>
```

省略 `--dataset` 准备全部适配；可重复传入该参数。完整版用 `--profile full` 和新的输出目录。
`quick` 为每个原始数据集确定性抽取 32 个问题、加入 256 个按哈希排序的干扰文档，保留全部正例/多跳证据。RGB 每个抽样问题再展开噪声情景。`full` 使用全部公开带标注问题与语料。DuRetrieval 全语料有 100001 篇，服务端输入上限已扩展为 150000 篇/256 MiB，CLI 与 HTTP 上限对应调整；需要足够内存和磁盘。

抽样按 SHA256(seed + NUL + case_key) 排序，与源文件行序无关。转换结果包括 dataset.jsonl、fixtures.jsonl、dataset.lock.json 和 JSON-compatible benchmark.yaml，后者由现有严格 YAML 解码器读取。输入 snapshot 保存答案别名、CMRC 字符跨度、Hotpot 标题/句号索引及 RGB AND-of-OR 标签。

### 来源与许可

| 数据源 | 固定划分 | 许可处理 |
|---|---|---|
| [C-MTEB/DuRetrieval](https://huggingface.co/datasets/C-MTEB/DuRetrieval) + [qrels](https://huggingface.co/datasets/C-MTEB/DuRetrieval-qrels) | corpus / queries / dev qrels | 数据卡未给出明确许可；标记 unverified |
| [BEIR/SciFact](https://huggingface.co/datasets/BeIR/scifact) + [qrels](https://huggingface.co/datasets/BeIR/scifact-qrels) | test qrels，全 corpus | 上游卡声明 CC-BY-SA-4.0 |
| [CMRC 2018](https://github.com/ymcui/cmrc2018) | squad-style-data/cmrc2018_dev.json | 当前固定仓库未发现明确许可文件；标记 unverified，保留官方引用 |
| [HotpotQA](https://hotpotqa.github.io/) / [固定镜像](https://huggingface.co/datasets/hotpotqa/hotpot_qa) | distractor/validation，7405 题 | 上游声明 CC-BY-SA-4.0 |
| [RGB](https://github.com/chen700564/RGB) | zh/en 的 refine、int、fact | CC-BY-NC-SA-4.0，仅非商业用途 |

许可未明确的数据默认拒绝准备。核实使用场景与上游条款后，操作人可显式传 `--accept-unverified-license`，该参数不代表项目已取得许可。转换产物仍受源数据条款约束，不统一归为 WeKnora 的 MIT。源码只包含自写的微型格式测试数据，不打包完整公开语料。

## 官方协议与端到端协议

DuRetrieval/SciFact 的官方检索协议使用完整语料和原 qrels。本实现保留分级 qrels，按原始文档去重计算 nDCG@3/10，使用与 [trec_eval ndcg_cut](https://github.com/usnistgov/trec_eval/blob/master/m_ndcg_cut.c) 一致的线性 relevance gain；小语料 quick 不能与官方排行榜比较。检索数据不伪造参考答案，跳过生成调用，答案指标为 N/A。

CMRC 官方任务是给定段落的跨度抽取；这里将段落建库再检索生成，另报 `answer_em`、中文字符 bag-of-token `answer_f1` 和现有 BLEU/ROUGE。字符 F1 **不是** CMRC 官方混合分词/LCS F1。Hotpot 的池化段落检索同样改变了每题十段的 distractor 协议；原 supporting-facts 标注完整保留，但文档召回不冒充官方句子或 joint F1。

RGB 使用每题独立的临时检索语料，避免其他题的正例抵消噪声。refine 生成 0/.2/.4/.6/.8/1 六种噪声比例；integration 至少保留各证据组一篇；counterfactual 使用错误证据与干扰材料。5 篇不足时保存实际篇数，不复制文档凑数。纯噪声情景评估拒答，其余按 AND-of-OR 答案组评分。此确定性情景构造和额外检索阶段均明确标记为改造协议，不能当作 RGB 官方得分。

`official_export.py` 可将完整预测导出为 TREC、CMRC 或 Hotpot scorer 输入，但不运行 scorer、不声称协议转换。Hotpot 没有模型预测的句子证据时拒绝官方导出，绝不复制 gold supporting facts 作为预测。官方脚本和最新协议见上述项目链接；需要官方成绩时必须另外按官方给定上下文与官方 scorer 完整运行。

## 基线、预算和执行

配置通过 `weknora eval run` 提交到现有持久化平台，结果落 evaluation_runs/cases/stages/metric_values。输入和提示词文本固定，生产 chunker 真正应用 size/overlap/strategy；分块索引映射回原始 fixture ID。门禁要求相同数据/语料哈希、模型与价格 snapshot、分块/检索/生成配置以及指标版本 v2；不同实验设置或旧 v1 基线返回 inconclusive，需单独审阅新基线。配置变更会写不同指纹；模型端点/关键配置漂移会中止恢复。临时语料只做索引，不派发脱离评测预算的异步摘要或 Wiki 任务。

先设置 `WEKNORA_HOST`、`WEKNORA_API_KEY`。本地固定模型可用零费用预算；所有非 local 模型（包括远程免费端点）均需显式付费开关。

```bash
# 初次基线只产生待审阅候选，不自动晋升
python scripts/evalops/suite.py run --input artifacts/datasets/quick \
  --output artifacts/baseline-candidate --establish-baseline

# 审阅通过后复制 baseline.candidate.json 至受控 baselines/quick.json
python scripts/evalops/suite.py run --input artifacts/datasets/quick-new \
  --output artifacts/candidate --baselines baselines/quick.json
```

重复执行应使用新的 preparation/output 目录，源缓存复用；旧报告不会被覆盖。基线 run 必须存在于当前评测数据库，不仅有一份 JSON 文件。只有没有基线导致的 inconclusive 可作为初次基线候选；它不表示质量门禁通过。

调用远程模型另外传 `--allow-paid --budget <已审阅预算.json>`。模板见 [budget.example.json](../../benchmarks/public/budget.example.json)。`maxCalls`、`maxInputBytes`、`maxOutputTokens` 强制约束每个 run 的上游调用；每次调用预留 `perCallCostNanos`，原子条件更新保证不会超过 `maxCostNanos`。失败与崩溃预留不返还，重启不会清零。每个 run 有独立上限，整套数据的最大预留为各 run 上限之和；缓存实验有三个 run 加一组 Wiki 实验，须据此分配预算。

每次费用上界必须覆盖指定字节/输出上限和实际厂商定价；模板中的金额只是配置示例，绝不是已核实报价。预留值不等于费用估计或正式账单，供应商内部重试/隐藏计费不在此本地计数层内；付费账号自身的额度限制仍应固定。模型价格通过 `/api/v1/evaluation/model-prices` 发布不可变版本；run 固定其价格 snapshot。无价格时显示 unpriced，不解释为免费。

## 一键验收与报告

完成迁移、依赖、模型、许可审阅和基线准备后：

```bash
python scripts/evalops/acceptance.py --profile quick \
  --cache artifacts/datasets/cache --output artifacts/acceptance-001 \
  --baselines baselines/quick.json --accept-unverified-license
```

这条命令先运行完整专项测试，再转换锁定数据，再运行回归，任一步失败即返回非零并保存已有日志。需要首次下载时显式加 `--download`。Windows PowerShell 可将命令写在一行执行。

每个 run 保存 run.json、gate.json、cases.jsonl、junit.xml、summary.md、provenance.json、benchmark.resolved.json 与带 SHA256 的 manifest；全量 case 分页收集，每页 200，不会只归档首屏。补充的 evidence/ 包含 case-details、stage、原文证据 IDs 及预测。suite.json 与 report-zh.md/report-en.md 分别归档中英文，失败 run 也保留。

CLI 等待前先写 run receipt。进程重启后可继续在页面查看同一 run，服务端启动后立即扫描，并每分钟重新扫描过期租约（单次扫描超时 30 秒）；用 `python scripts/evalops/collect.py --run <id> --output <新目录>` 只读导出终态任务。预算和已完成 checkpoint 都保存在数据库，包括无生成答案的纯检索 checkpoint。恢复须验证源数据/模型/价格/配置仍可匹配，不能用重新提交新任务替代恢复实验。已提交 checkpoint 的恢复避免再次调用；调用已发出但 checkpoint 未提交的崩溃窗口仍可能重试，不能承诺供应商请求 exactly-once，已预留预算不会退还。

## 缓存实测

```bash
python scripts/evalops/cache_experiment.py --config <准备后的benchmark.yaml> \
  --output artifacts/cache-001 --execute --wiki
```

远程实验加 `--allow-paid --budget <已审阅预算.json>`。脚本通过生产 API 创建三个相同语料索引：禁用缓存、隔离 namespace 冷缓存、同 namespace 暖缓存。输出账本原始行、embedding 上游子批调用数/逻辑调用数、命中/未命中文本、耗时和带状态的费用，不使用 fake provider 制造实验结果。测重建索引时排除带 case_id 的问题 embedding。

使用单实例或固定 worker 亲和性；缓存为有界的进程内 TTL 缓存，重启后变冷。Wiki 使用现有固定页面渲染器和 legacy/stable 提示词，交替顺序重复调用，未知缓存用量保持 inconclusive。真正有 provider-reported 数据才能填写收益。完整结果填写 [报告模板](report-template.md)。

## CI 与阻断设置

[EvalOps workflow](../../.github/workflows/evalops.yml) 在 PR 运行快速专项回归，每周日 UTC 19:17（北京时间周一 03:17）触发完整评测。报告始终上传，保留 30/90 天。测试脚本含门禁拒绝退化的断言，真实 E2E 使用受控基线作配对比较；默认 recall/MRR 的 0.05 是相对下降 5% 的阈值，95% bootstrap 置信区间和最少配对数不足时不予放行。

真实 E2E runner 必须是一次性隔离环境 `evalops-ephemeral`：无付费凭据，local 固定模型权重，已核实哈希的只读数据缓存，恢复包含已审阅 baseline run 的测试数据库快照，独立租户/API key 和完整 `.env`。它在当前 checkout 构建 app，不能指向运行旧代码的共享测试服务器。配置 workflow 中 vars/secrets 和 `evalops-local` environment；缺配置/基线必须失败。fork PR 不向该 runner 分发不可信代码，维护者审阅后用受信分支运行 E2E。

GitHub 分支保护必须手动把 `EvalOps quick regression` 和适用的 `EvalOps end-to-end gate` 设为 required checks；提交 workflow 文件本身不会改变仓库保护规则。基线更新需人工审阅新代码、锁文件、完整报告和失败案例，保存新数据库快照，不因本次失败自动改阈值或基线。本轮没有推送，所以远程 CI 尚未创建这些检查。

## 后续验证顺序

1. 本轮空库与主线旧库升级已验证；PostgreSQL 检索扩展和迁移回滚仍未验证。用户确认没有旧评测分支数据库，当前环境不需要桥接。
2. 本轮已使用独立 Go 1.26/Node 22 完成离线专项、前端 type-check/build 与服务端编译。复跑时显式选择匹配工具链，避免 PATH 中原 Go 1.16.15；平台差异见验证记录。
3. 固定模型/价格、准备 quick 数据和人工批准基线，完成正常回归与真实退化注入，检查退出码、页面定位、JUnit。
4. 运行中重启 app/worker，核对旧 run ID、成功 case/checkpoint、预算预留、重复账本、临时资源释放与租户隔离。
5. 执行 full 和缓存 A/B，填写报告；只把实际有证据的数据写入结论。
6. 作者决定最终代码提交及 Tag 后再填官方 [submission.yaml](../../submission.yaml)。本轮不创建 Tag、不推送、不发送邮件。官方模板记录 Tag 所指代码 SHA，后续提交材料可再产生独立 commit。

八种解析引擎对比是选做项，本轮不以占位结果冒充完成。
