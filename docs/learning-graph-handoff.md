# 课题四交接 2026年9月6日

本轮完成实现与验证准备，**未运行测试、评测、CI、数据库迁移或用户实验**，未调用付费模型，未推送或创建 Tag。旧分支通过记录不能代表本次合并版本。

## 基线与隔离

- Worktree：`C:/Users/Zherui/Desktop/WeKnora-learning-graph`；分支 `codex/rhino-learning-graph`。
- 从远程 `4c6c66bc` 建立 worktree，fetch 后合并 `origin/main`（`3d3bb7f6`），合并提交 `07cf8b99`。普通冲突仅涉及 SQLite schema 测试，未发现需要用户裁决的逻辑冲突。
- 保留全部主线迁移及编号，课题迁移顺延为 PostgreSQL `000092_learning_graph`、SQLite `000014_learning_graph`。不兼容旧课题分支 85/12 迁移记录，不对其他任务数据库 force 或降级。
- Docker 项目 `weknora-learning-graph`；原型库 `weknora_learning_graph`；临时验收库 `weknora_learning_graph_test`。API 18084、UI 18085、PG 15484、Redis 16384、验收 PG 15485，均绑定本机回环地址。
- 原工作区文件和分支不变；所有开发、配置、依赖和输出留在本 worktree。未启动服务或重建数据库。

## 完成内容

复用现有 Wiki 图谱和 Learning 面板，保留画像查看、导出、删除、权限和来源追溯。新增主动记忆条目映射和分页同步，遵守记忆开关；显示拒识和不确定性，不复制私人记忆全文。

算法 `learning-graph/v2` 对浏览、点击、引用、记忆、自报和词法复述共同封顶，不能单独达到 mastered。画像与推荐从当前证据和时间重算。结构化练习由有来源的题目快照确定性评分，同一题目版本只计首次作答；整个答题及证据写入与 clear 共用事务锁。保留 generation/tombstone，改用显式记忆 sync，避免晚到聊天回答删除后捕获新代际重建资料。

补充独立 Compose、跨平台启动/验收脚本、无模型演示种子、客观练习/事务/作用域测试、生产算法研究命令、配对聚类 bootstrap、标注协议、报告模板、官方格式 submission 模板。

## 后续命令

需要 Docker Compose v2、Go（见 go.mod）、CGO C/C++ 工具链、Node/npm、Python 3；尚未检查这些运行依赖。

```powershell
cd C:/Users/Zherui/Desktop/WeKnora-learning-graph
python scripts/learning-graph.py prepare
python scripts/learning-graph.py up
# UI 创建空知识库后，使用其 UUID：
python scripts/learning-graph-seed.py --kb <KB_UUID>
python scripts/learning-graph.py verify
python scripts/learning-graph.py down
```

verify 只重建临时测试服务，日志和状态保存在 `.local/learning-graph/verification/`。它不开展真实研究。研究流程见 [协议](../benchmarks/learning-graph/study/PROTOCOL.md)。

## 已知问题与限制

- 尚未编译、运行或验收；环境依赖、合并兼容性、迁移和浏览器交互均待实际验证。只做了gofmt与git diff静态检查。
- 已生成独立本地配置，未发现上述端口监听。Docker Desktop Linux引擎当前未运行，后续需先启动Docker；未读取或改动任何运行数据库。
- 结构化练习是形成性反馈，Wiki 编辑者能看到答案元数据，不能作为防作弊考试。词法复述不能理解否定、事实错误或同义改写，仅提供辅助反馈。
- 权重和阈值是工程假设，尚未校准。独立标注与历史答题数据尚未采集，不能由合成数据推导真实效果。
- 同题版本仅计首次作答，新迁移题需作者发布新版本。无题库页面只有阅读和复述，不会通过反复复述变绿。
- 节点身份取 Wiki slug，重命名需显式重新关联；画像仍为全量同步读写，大画像容量和多请求一致性待压力验证。
- 清空学习画像不会删除长期记忆；再次显式 sync 是重新导入，已 tombstone 的来源仍拒绝。
- 官方只要求设计说明、可运行原型、一种有效性验证方式、隔离和画像管理。8–12 人实验、推荐接受率目标、固定演示时长均为可选扩展。
