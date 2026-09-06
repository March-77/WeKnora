# 课题四离线有效性验证协议

本文件保留原人工独立标注路径，尚未获得匹配中文课程的人工标注。已实际执行的公开数据路径见 [PUBLIC_PROTOCOL.md](PUBLIC_PROTOCOL.md)，来源许可见 [DATA.md](DATA.md)，真实结果见 [RESULTS.md](RESULTS.md)。公开标签不要求伪造 annotator/adjudication；不招募用户、不调用模型生成标签。

## 数据与冻结

从有权使用的中文技术课程或团队自有教材中选择两个课程，冻结教材和 Wiki 页。优先使用教材作者已有、允许二次分析的匿名答题记录；没有这样的记录时，掌握度部分保持缺失，不能编造真实结果或让标注员猜测作答结果。公开数据需记录下载地址、版本、许可、字段转换和去重规则，不同知识点体系需人工核对后映射到 Wiki。

`development.json` 是人工编写的合成管线例子，含虚构二元结果，只用于回归。`annotation-template.json` 是空模板，会被研究命令拒绝；不得把模板或 development 简单改状态后冒充独立数据。旧 `fixtures/calibration-cases.jsonl` 的 prediction 是手填数值，只校验 Brier/ECE 公式。

建议准备 100 个映射案例（别名、歧义、无关、中文口语、来源引用），至少 50 条具有历史证据及后续独立题结果的节点序列，以及 30 个候选阅读集合。数量是建议，允许更少，但必须报告有效样本数和适用边界。

按课程/学习者分组划分 development 和 test。同一学习者、同一题目版本和文本近重复不跨拆分，test 冻结后不再据其标签调阈值。原始标注存于私有目录，公开只保留匿名群组、必要文本和许可允许的教材片段。

两位标注员独立阅读教材，不看算法输出，标注映射目标或拒识、下一步推荐相关性。保存原始标签和裁决记录，报告一致率、Cohen kappa；分歧经第三人或联合复核裁决。`annotators` 使用假名，`adjudicated` 只在真实裁决后为 true。标注员不主观给掌握概率。

## 三条评估链

| 链路 | 输入与标签 | 对照 | 指标 |
| --- | --- | --- | --- |
| 映射 | 截止时刻记忆/学习文本、授权 Wiki 候选；独立标注 slug 或拒识 | 唯一标题精确匹配 | Precision、Recall、拒识率、准确率，按 stratum 分层 |
| 掌握度 | 截止前真实证据；截止后未参与计算的不同题目正确/错误 | 阅读次数线性基线、0.5 先验 | Brier、10 桶 ECE、每桶数量/概率和/结果和 |
| 推荐 | 截止前证据重放状态、授权先修图、盲评相关节点集合 | 相同合格候选池按度数排序 | Precision@5、Recall@5、NDCG@5、MRR |

程序调用生产 `MapEvidence`、`CalculateMastery`、`InvalidPrerequisiteCandidates`、`RankRecommendations`，不接收模型预测的掌握分。`histories` 用来重放推荐状态。必须 `outcome_at > as_of`，历史证据不得来自未来。题目及答案经教材维护者审核，不可更换答案而复用版本。

`mapping_input` 仅填写真实来源线索，不能把人工标签填入 `NodeSlug`；`excluded` 只能来自权限/归档/屏蔽事实，不能从相关性标签推导。候选集合包含先修页，缺失或循环依赖排除。两种排序共用合格集合，评估的是排序增益；权限正确性由工程测试验证，共用过滤不是优于基线的证据。

## 文件与命令

结构参照 `development.json` 和 Go `dataset/studyCase` 定义。证据采用生产字段名 `EvidenceType`、`Direction`、`Weight`、`OccurredAt`、`HalfLifeDays`。真实完成标注后方可使用 `status: human_adjudicated`、`split: test`；注明来源、许可和冻结协议。以下研究命令需要 Go 1.26（本机原有 Go 1.16 不适用），且必须在获得评测执行授权后运行；工程验收脚本使用的 Go 容器不会升级本机工具链。

```bash
go run ./cmd/learning-graph-study -input .local/learning-graph/study-test.json -output .local/learning-graph/study-report.json
python scripts/learning-graph-intervals.py .local/learning-graph/study-report.json --output .local/learning-graph/study-intervals.json
```

只检查开发管线时显式允许合成数据，输出不能作为有效性证据：

```bash
go run ./cmd/learning-graph-study -input benchmarks/learning-graph/study/development.json -allow-regression -output .local/learning-graph/study-regression.json
```

报告保存 dataset SHA256、commit、dirty、Go/算法版本和逐例输出，禁止覆盖已有报告。配对 bootstrap 按匿名学习者/课程群组抽样，seed=20260906、2000 次，报告 production-minus-baseline 的 95% percentile 区间；Brier 负差才是改善。群组不足或分母为零时返回 null，不填 0，不宣称显著。

## 解释边界

人工相关性只说明推荐与专家判断一致，不证明在线接受率；后续题预测校准不证明学习增益或因果效果。报告失败案例和负结果，参考 [报告模板](REPORT_TEMPLATE.md)，未执行项保留为“未运行”。真人实验和固定接受率目标是可选扩展。
