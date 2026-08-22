# Evaluation Results

本目录故意不附预造结果。固定 fixture 本身不是效果结论。

只有在某个明确 commit 上真实执行 `go run ./cmd/learning-graph-eval` 后，才能添加结果。结果必须符合 `../schemas/evaluation-result.schema.json`，携带 fixture SHA256、完整 commit SHA、实际命令、环境、逐层指标及 `synthetic_fixture: true`。

真实用户研究的 Brier/ECE、推荐接受率或任务完成效果不得混入 synthetic regression result；它们需要单独的数据卡、研究协议和局限说明。
