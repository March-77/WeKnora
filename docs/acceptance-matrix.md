# Learning Graph 验收矩阵

本矩阵把课题四要求映射到可重复命令和证据文件。状态只有三类：

- `待自动运行`：代码或夹具可由 CI/本地命令验证，但本文尚未附一次最终提交运行结果；
- `待真实研究`：必须采集真实、合规数据，固定回归夹具不能替代；
- `已达成`：仅在最终 commit 上实际执行命令并把结果文件、环境和 commit SHA 一并归档后使用。

当前文件不预造任何真实效果结论。建议目标不是已达成事实。

## 自动化工程门禁

| ID | 要求 | 自动化断言 | 命令 | 证据 | 当前状态 |
| --- | --- | --- | --- | --- | --- |
| LG-MIG-01 | SQLite fresh migration | 最新 migration version、六类 Learning 表/索引/列存在、dirty=false | `go test ./internal/database -count=1 -run 'TestSQLiteMigrations'` | 测试日志 | 待自动运行 |
| LG-MIG-02 | SQLite 存量升级 | 从上一版本升级保留 sentinel 数据，删除级联和 JSON round-trip 正常 | 同上 | 测试日志 | 待自动运行 |
| LG-MIG-03 | PostgreSQL 迁移往返 | fresh up、latest down 1、up 1；schema version/dirty 正确 | `WEKNORA_TEST_POSTGRES_DSN=... go test ./internal/database -count=1 -run 'LearningGraphPostgres'`；Stock PostgreSQL DSN 需附带 `options=-c app.skip_embedding=true`，App CI 已配置 PostgreSQL 16 | CI/本地日志 | 待自动运行 |
| LG-MIG-04 | Lite 编译 | `sqlite_fts5` build tag 下 server 可编译 | `go build -tags sqlite_fts5 -o /tmp/weknora-lg-lite ./cmd/server` | CI 日志 | 待自动运行 |
| LG-SCOPE-01 | scope 只能来自认证上下文 | 写 DTO 无 tenant/subject/user/weight/mapping score/generation；伪造字段失败 | `go test ./internal/handler ./internal/router -count=1 -run 'Learning'` | 测试日志 | 待自动运行 |
| LG-SCOPE-02 | subject 与 tenant 隔离 | 同租户异 subject、同 subject 异租户互不可见；外域 ID 与不存在 ID 同为 404 | `go test ./internal/application/repository ./internal/application/service/... -count=1 -run 'Learning.*(Scope|Tenant|Subject|NotFound)'` | 测试日志 | 待自动运行 |
| LG-SCOPE-03 | KB 权限先于推荐 | 不可读 KB 页面不进入候选，响应不泄露标题/slug | `go test ./internal/application/service/... ./internal/router -count=1 -run 'Learning.*Permission'` | 测试日志 | 待自动运行 |
| LG-EV-01 | 证据幂等 | 相同来源键重试不重复累计 | `go test ./internal/application/service/... -count=1 -run 'Learning.*Idempot'` | 测试日志 | 待自动运行 |
| LG-EV-02 | 删除确定重算 | 删除后状态等于从未写入该证据；固定 as_of 下与写入顺序无关 | `go test ./internal/application/service/... -count=1 -run 'Learning.*(Delete|Recompute|Order)'` | 测试日志 | 待自动运行 |
| LG-EV-03 | 清空后不复活 | clear 提升 generation；旧异步 sync/session 完成写回被拒绝 | `go test ./internal/application/service/... -count=1 -run 'Learning.*(Generation|Tombstone|Clear)'` | 测试日志 | 待自动运行 |
| LG-EV-04 | 导出边界 | 只导出当前 scope/KB；v1 无数量上限且完整导出，未来若限量必须显式 `truncated` | `go test ./internal/handler ./internal/application/service/... -count=1 -run 'Learning.*Export'` | 测试日志 | 待自动运行 |
| LG-MAST-01 | Beta 公式 | 空先验 0.5/0；正负证据、confidence、边界和非法数值符合版本规则 | `go test ./internal/types ./internal/application/service/... -count=1 -run 'Learning.*(Mastery|Beta|Confidence)'` | 测试日志 | 待自动运行 |
| LG-MAST-02 | 衰减 | 固定 clock；未来时间不放大，旧证据向先验衰减 | `go test ./internal/application/service/... -count=1 -run 'Learning.*Decay'` | 测试日志 | 待自动运行 |
| LG-MAST-03 | 弱证据封顶 | 任意数量浏览/推荐点击不能单独进入 mastered；单次自报不能直接变绿，错题保留强负向影响 | 同上 | 测试日志 | 待自动运行 |
| LG-REC-01 | 推荐硬约束 | 先修未满足、权限不足、删除、归档、屏蔽、环节点违反数为 0 | `go run ./cmd/learning-graph-eval -fixtures benchmarks/learning-graph/fixtures -check` | evaluator JSON/stdout | 待自动运行 |
| LG-REC-02 | 推荐确定性与 MMR | 固定输入/λ 输出稳定、tie-break 固定且分支不过度集中 | 同上 | per-case 结果 | 待自动运行 |
| LG-REC-03 | 解释可审计 | 每条推荐的 reason code 都由组成分支持；无凭空文案 | Go 单测 + evaluator | 测试日志 | 待自动运行 |
| LG-SESSION-01 | 最小学习闭环 | 创建会话、一次性完成、结构化评分、证据/状态/推荐同步更新 | `go test ./internal/application/service/... ./internal/handler -count=1 -run 'Learning.*Session'` | 测试日志 | 待自动运行 |
| LG-SESSION-02 | 费曼 rubric | 关键要点覆盖率、命中/缺失明细、服务端映射权重、无效输入不产证据、rubric version 留存 | `go test ./internal/application/service/learning -count=1 -run '(Session|Rubric)'` | 测试日志 | 待自动运行 |
| LG-API-01 | API 契约 | 全部 route/method 存在，错误与分页边界固定 | `go test ./internal/router ./internal/handler ./docs -count=1 -run 'Learning'` | 测试日志 / API 文档 | 待自动运行 |
| LG-UI-01 | overlay 与反馈逻辑 | 节点状态、证据时间线、推荐原因、合并逻辑可重复 | `cd frontend && npm test` | Node test 日志 | 待自动运行 |
| LG-UI-02 | 非颜色唯一区分 | 状态具备文字/图例/纹理或形状，键盘焦点可达 | 前端单测 + `demo/runbook.md` 人工检查 | 日志与截图 | 待自动运行 |
| LG-DOC-01 | 文档可构建 | Markdown 链接、Mermaid、VitePress build、JSON/JSONL schema 通过 | `make learning-graph-docs-check` | 命令日志 | 待自动运行 |
| LG-ALL-01 | 一键验收 | 后端、迁移、evaluator、前端、文档、demo preflight 全部运行 | `make learning-graph-acceptance` | 完整日志 | 待自动运行 |

## 离线算法与数据门禁

| ID | 指标 | 口径 | 建议门槛 | 当前状态 |
| --- | --- | --- | --- | --- |
| LG-MAP-01 | 映射 Precision | 接受映射中命中标注答案的比例；按 exact/title/lexical 分层 | 总体建议 ≥90% | 待自动运行 |
| LG-MAP-02 | 映射 Recall | 有可映射答案的 case 中正确接受比例 | 必须报告；门槛在冻结标注集后确定 | 待自动运行 |
| LG-MAP-03 | 拒识质量 | ambiguity/unrelated 中正确拒识比例和总体拒识率 | 必须报告，禁止全部拒识 | 待自动运行 |
| LG-MAP-04 | 数据量与分层 | `mapping-cases.jsonl` 唯一 ID、合法 schema、至少 100 条且五层齐备 | 100% schema 通过 | 待自动运行 |
| LG-CAL-01 | Brier/ECE 实现 | 固定小夹具验证公式、bin 边界、空 bin | 精确命中 golden | 待自动运行 |
| LG-CAL-02 | 真实校准改善 | 保留题实际正确率对照证据模型、阅读次数/其他基线 | 必须真实采集后报告 | 待真实研究 |

`mapping-cases.jsonl` 是 synthetic/curated regression fixture，只适合证明映射实现和回归稳定性。它不能证明真实用户场景达到目标。`calibration-cases.jsonl` 同样只验证指标管线，不是效果结论。

## 真实研究与现场材料

| ID | 要求 | 最低证据 | 当前状态 |
| --- | --- | --- | --- |
| LG-RES-01 | 掌握度校准 | 预注册口径、保留题、Brier/ECE/分桶曲线、基线、匿名原始记录、局限 | 待真实研究 |
| LG-RES-02 | 小规模体验 | 8～12 人交叉设计；完成率、耗时、保留题、接受率、解释理解；效应量和置信区间 | 待真实研究 |
| LG-RES-03 | 推荐接受率 | 明确定义曝光、接受、去重和观察窗；建议目标 ≥60% | 待真实研究 |
| LG-DEMO-01 | 六分钟无剪辑演示 | 最终 commit、环境、预置数据、逐分钟脚本、失败恢复与备用录屏 | 待真实研究 |
| LG-SUB-01 | 最终提交 | 官方 schema 的 `submission.yaml`、最终 tag、完整 SHA、二者一致 | 待官方通知 |

## 最终冻结记录模板

最终提交时复制下表到归档结果，不要提前填写：

| 字段 | 值 |
| --- | --- |
| commit SHA | `待冻结` |
| tag | `待冻结` |
| PostgreSQL version / result | `待运行` |
| SQLite version / result | `待运行` |
| `make learning-graph-acceptance` | `待运行` |
| fixture SHA256 | `待运行` |
| mapping P/R/rejection | `待运行` |
| Brier/ECE real study | `待真实研究` |
| demo video/checksum | `待真实研究` |

所有结果必须来自同一最终 commit；如果失败与环境有关，应记录完整命令、环境和错误，不可改写为通过。
