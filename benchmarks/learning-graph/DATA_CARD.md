# Learning Graph Regression Fixtures Data Card

## 概要

| 字段 | 内容 |
| --- | --- |
| 名称 | Learning Graph synthetic/curated regression fixtures |
| 版本 | 1 |
| 目的 | 映射、掌握度、先修过滤、MMR 与校准指标的离线工程回归 |
| 数据主体 | 无；全部为合成技术主题与虚构事件 |
| 真实用户数据 | 无 |
| 敏感属性 | 无 |
| 允许用途 | 单元/集成测试、算法回归、演示预检、公开复现 |
| 禁止用途 | 声称真实学习效果、用户画像推断、教育能力诊断、训练个人模型 |

## 来源与构造

主题来自通用的软件工程、检索、数据库和统计概念。文本由贡献者为本仓库人工整理或合成，不复制用户对话，也不从生产日志抽样。

`mapping-cases.jsonl` 采用五层平衡设计，每层 20 条：

1. source ref 精确映射；
2. 标题/alias 唯一精确映射；
3. 词法弱映射；
4. 歧义拒识；
5. 无关拒识。

每条 case 都内联候选页面，便于代码评审者不启动 Wiki 服务也能检查预期。它刻意包含易混同名词，测试“宁可拒识、不强配”的行为。

`prerequisite-graph.json` 和 `evidence-sequences.json` 是小型确定性图/事件序列。`calibration-cases.jsonl` 的 outcome 是为覆盖概率 bin 而合成，不代表任何人的答题结果。

## 标注说明

- `decision=map` 时必须给出唯一 `slug` 和预期 `method`。
- `decision=reject` 时 `slug=null`，reason 为 `ambiguous` 或 `no_relevant_candidate`。
- 精确层由结构字段决定；词法层由输入语义和候选标题人工检查。
- 歧义层要求至少两个合理候选且分数 margin 不足。
- 无关层要求所有候选都与输入不同主题。

修改 fixture 时至少由另一名贡献者检查：case ID 唯一、预期符合文字、候选没有泄露答案的特殊标记、五层数量仍满足门禁。

## 质量检查

```bash
make learning-graph-eval
make learning-graph-docs-check
```

自动检查应覆盖：

- JSON/JSONL 可解析且 schema version 正确；
- 100 条 mapping case、五层各至少 20 条；
- case ID 唯一；
- map/reject 字段组合合法；
- candidate slug 在单 case 内唯一；
- 时间、概率、权重和分数范围合法；
- prerequisite slug 引用和预期禁止集合一致。

## 限制

- 平衡分层不代表生产流量分布，不能直接推算线上总体 Precision/Recall。
- 技术主题比自然语言学习主题更规整，真实 alias、跨语言和噪声可能更难。
- 内联 lexical score 用于固定决策边界，不评估 embedding/检索器本身。
- 校准数据是公式回归，不可用于宣称模型校准优于基线。
- fixture 不覆盖儿童、医疗、考试等高风险教育场景。

## 真实研究要求

若未来加入真实研究，必须另建清晰隔离的数据卡和目录，并至少记录：招募/同意、匿名化、任务与保留题、排除标准、基线、观察窗、样本量、效应量/置信区间、撤回与删除流程。小样本不宣称普遍显著。

## 隐私与删除

本数据集没有个人数据。若有人误提交真实 token、账号、聊天或内部资料，应立即从当前分支移除并按仓库安全流程处理；仅在后续 commit 删除不足以撤销 Git 历史泄露。

## 本轮有效性验证准备

独立标注协议、生产算法对比和报告模板见 [study/PROTOCOL.md](study/PROTOCOL.md)。所有fixtures与study/development均为回归数据；本轮未运行任何评测，尚无真实有效性结果。真人实验为可选，不是官方底线。
