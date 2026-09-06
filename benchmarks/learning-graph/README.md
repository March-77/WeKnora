# Learning Graph 离线评测

本目录保存 Learning Graph 的固定、无网络回归夹具与结果格式。目标是让映射、掌握度、推荐约束和校准指标可以在任意机器上复跑，而不是用一张截图代替证据。

## 重要声明

- `fixtures/` 全部是 synthetic/curated regression data，不含真实用户聊天、账号或个人画像。
- 固定夹具只能验证实现正确性与回归稳定性，不能证明真实用户学习效果。
- `calibration-cases.jsonl` 只验证 Brier/ECE 管线和分桶边界；不得把它的数值写成“真实校准提升”。
- 真实用户研究必须另行完成知情、匿名化、预注册口径和保留题设计，并按 `DATA_CARD.md` 记录。
- `results/` 默认没有结果报告。只有在最终 commit 上真实运行 evaluator 后才能添加带 provenance 的结果。

## 目录

```text
benchmarks/learning-graph/
├── README.md
├── DATA_CARD.md
├── fixtures/
│   ├── mapping-cases.jsonl
│   ├── calibration-cases.jsonl
│   ├── calibration-expected.json
│   ├── prerequisite-graph.json
│   └── evidence-sequences.json
├── schemas/
│   ├── mapping-case.schema.json
│   ├── calibration-case.schema.json
│   ├── calibration-expected.schema.json
│   ├── prerequisite-graph.schema.json
│   ├── evidence-sequences.schema.json
│   └── evaluation-result.schema.json
└── results/
    └── README.md
```

## 运行

```bash
go run ./cmd/learning-graph-eval \
  -fixtures benchmarks/learning-graph/fixtures \
  -check
```

`-check` 应验证 schema、唯一 ID、最小数据量、五个 mapping stratum、确定性算法 golden 和推荐违反数为 0，并把指标输出到 stdout，不修改仓库。

生成归档结果时显式指定输出目录：

```bash
go run ./cmd/learning-graph-eval \
  -fixtures benchmarks/learning-graph/fixtures \
  -output /tmp/learning-graph-eval.json
```

归档前给 fixture 和结果计算 SHA256：

```bash
shasum -a 256 benchmarks/learning-graph/fixtures/* /tmp/learning-graph-eval.json
```

## Mapping 指标

`mapping-cases.jsonl` 固定 100 条、每层 20 条：

| stratum | 含义 | 预期 |
| --- | --- | --- |
| `source_ref_exact` | knowledge/source ref 与 Wiki `source_refs` 精确相交 | 接受且方法为 exact |
| `title_alias_exact` | 规范化标题或 alias 唯一精确命中 | 接受 |
| `lexical` | 非精确措辞，但第一候选超过阈值且领先第二名 | 接受 |
| `ambiguous_reject` | 两个合理候选并列/间隔不足 | 拒识 |
| `unrelated_reject` | 候选与输入无关或低于阈值 | 拒识 |

计算：

```text
precision = correct_accepted / all_accepted
recall = correct_accepted / all_mappable_cases
rejection_rate = all_rejected / all_cases
reject_accuracy = correct_rejected / all_expected_reject_cases
```

必须同时报告总体和分层结果。只报告 Precision 会奖励“全部拒识”；只报告 Recall 会奖励强配。

## 推荐约束

`prerequisite-graph.json` 包含：满足/不满足先修、归档、屏蔽、权限拒绝、缺失先修和先修环。硬门禁为：

```text
prerequisite_violations = 0
permission_violations = 0
deleted_or_blocked_violations = 0
cycle_violations = 0
```

排序和 MMR 结果使用固定 λ、固定分量和 slug 字典序 tie-break。夹具不调用在线模型。

## 掌握度与校准

`evidence-sequences.json` 在固定 `as_of` 下覆盖空先验、正负证据、衰减、删除、浏览封顶、未来时间和顺序不变性。浮点比较使用明确 tolerance。

`calibration-cases.jsonl` 为公式回归数据，包含模型预测、二元 outcome、阅读次数和明确的基线预测。基线预测已固化在每行的 `baseline_prediction`，避免不同 evaluator 擅自改变换算口径；`calibration-expected.json` 保存 10 个等宽分桶、Brier 与 ECE 的 golden。Evaluator 至少输出：

- Brier Score；
- 固定 bin 的 ECE；
- 每 bin 的 count、mean confidence、empirical accuracy；
- 基线同口径指标。

这些 synthetic outcome 没有外部效度。真实研究结果必须放在独立、明确标注的数据/报告中。
Golden 仅用于捕获指标实现、桶边界与空桶处理的回归；它不是“模型优于基线”的效果报告。

## 结果 provenance

一个可归档结果至少包含：

- `schema_version`、`generated_at`；
- 完整 commit SHA；
- algorithm/mapping/rubric version；
- 每个 fixture 的 SHA256；
- 实际命令与 Go/OS/arch；
- 总体与分层指标；
- 每 case 的 prediction、expected 和 failure reason；
- `synthetic_fixture: true`。

不得包含 API Key、token、真实聊天正文、真实用户 ID 或不可公开数据。

## 本轮有效性验证准备

独立标注协议、生产算法对比和报告模板见 [study/PROTOCOL.md](study/PROTOCOL.md)。所有fixtures与study/development均为回归数据；本轮未运行任何评测，尚无真实有效性结果。真人实验为可选，不是官方底线。
