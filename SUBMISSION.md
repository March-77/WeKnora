# WeKnora 课题四：提交入口

本成果实现 Wiki 知识节点上的个人学习画像：记忆关联/拒识、来源可核验的形成性练习、证据驱动的状态与推荐，以及租户/用户隔离、查看、导出和删除。**工程与真实教材流程已验证；整体算法优势未建立。** 当前本地代码和材料可审阅，正式提交尚待真实身份、公开地址和发布授权。

- **设计与关键代码**：[设计](docs/learning-graph.md)；[服务/映射/掌握度/推荐/练习](internal/application/service/learning/)；[持久化](internal/application/repository/learning.go)；[API与权限](internal/handler/learning.go)；[图谱面板](frontend/src/views/knowledge/wiki/LearningGraphPanel.vue)；[练习弹窗](frontend/src/views/knowledge/wiki/LearningCheckDialog.vue)。
- **启动与新空库复演**：[REPLAY](demo/REPLAY.md)，包含前置条件、参数化命令、真实Wiki等待点及故障排查；无需旧私有登录文件。
- **真实教材**：[固定包](demo/textbook/manifest.json)，仅《Hello 算法》数组、链表、栈三节，作者/出处/CC BY-NC-SA 4.0/版本/下载时间/整理步骤/hash均保留。
- **演示与截图**：[按顺序观看](demo/TOUR.md)、[本轮实际记录](demo/FINAL_RUN.md)。截图是运行浏览器原图，含AX、时间线、失败与修复；没有设计稿或假录屏。
- **自行录屏**：[8–10分钟逐镜头剧本](demo/RECORDING_SCRIPT.md)、[备好数据与答案](demo/recording-data.json)；[分支精简说明](docs/learning-graph-cleanup.md)。
- **验证与证据**：[验收矩阵](docs/acceptance-matrix.md)、[机器汇总](demo/hello-algo-results.json)、[公开证据目录](demo/evidence/final/)、[文件hash索引](demo/evidence/index.json)。证据已纳入仓库，不依赖忽略的私有目录。
- **有效性与负结果**：[公开研究报告](benchmarks/learning-graph/study/RESULTS.md)、[数据与复现](benchmarks/learning-graph/study/DATA.md)、[逐项协议](benchmarks/learning-graph/study/PUBLIC_PROTOCOL.md)。未新增受试者、中文独立标签或扩大实验。
- **提交材料**：[submission.yaml](submission.yaml)、[邮件草稿](demo/SUBMISSION_EMAIL.txt)、[官方规则核对](docs/official/REQUIREMENTS.md)。尚未推送、公开上传、创建最终Tag或发邮件。

## 冻结版本与实际验证

最终代码：`68a66e50f6fec1b533a44f49ec8a85a3e6186910`，分支 `codex/rhino-learning-graph`。完整命令 `python scripts/learning-graph.py verify` 于2026-09-09 15:41:10Z–15:47:03Z运行353.658秒，开始/结束同一完整SHA且均干净。Go1.26.8、Node24.14.1、Python3.13.11、Docker29.7.2。

Go测试/子测试1,687通过（10包），前端608、国际化11、Python12通过；主验收各项失败0/跳过0。生产构建、资产和文档站构建通过；59文档144内部链接无失效、61幅Mermaid无失败。另测普通对话/记忆2包：257通过、0失败、2跳过；跳过为原有需模型配置的TestPromptEval与TestTopicMergeEval，不冒充通过。完整[主日志](demo/evidence/cleanup-20260909/acceptance.log)、[状态](demo/evidence/cleanup-20260909/status.json)、[额外回归日志](demo/evidence/cleanup-20260909/chat-memory.log)可审阅。构建仍有大chunk警告，未声称压力/移动端性能通过。

本次[精简](docs/learning-graph-cleanup.md)移除普通对话的闲置学习服务注入、脚本无用声明；学习服务/仓储、前端、Wiki竞态脚本与此前3a9f4013字节相同。真实Wiki确定性竞态仍引用干净fc8410e9的实际运行，9月6日弹窗复核仍引用3a9f4013的实际截图；没有把它们改写为本次重新拍摄。新版镜像重启后[读回](demo/evidence/cleanup-20260909/runtime-readback.json)仍为generation5、证据/会话0、2节点未知且置信度0。此前[verify](demo/evidence/final/verification/status.json)和所有失败记录保留，后续材料提交不改行为代码。

## 官方底线与提交条件

[已保存课题文档](docs/official/topic-brief.txt)要求设计说明、可运行原型、一种有效性验证方式、租户隔离及查看/导出/删除；允许只实现开放方向的一部分。离线评估已经执行，负结果如实报告；官方没有要求指标必须优于基线，也没有指定真人样本量。

[已保存流程指引](docs/official/submission-guide-2026.txt)要求代码仓库公开可访问、最终Tag、完整SHA、README、运行/测试命令和submission.yaml，最终发至 `wxg_prc_cpg@tencent.com`，截止为 **2026年9月13日00:00（北京时间，即9月12日结束）**。未要求PPT或视频，故提供可操作脚本与原始截图，不制造额外格式。指引说明若群里有更新通知以最新通知为准；本地保存版本与hash见[sources.json](docs/official/sources.json)，没有假称访问了私人群通知。

发布候选：现有远端 `https://github.com/March-77/WeKnora`，分支 `codex/rhino-learning-graph`；拟创建 `rhino-2026-final-4` 指向上述最终代码SHA。这些是待授权目标，**不是已存在的公开成果地址或Tag**。确认真实姓名、GitHub身份和成果地址后填入YAML；获授权才推送代码/材料并创建不可移动的最终Tag，随后验证公开链接。邮件发送还需明确授权，当前仅草稿。

## 限制

映射召回提高但精度下降；EdNet掌握度Brier0.250205未胜简单先验，推荐NDCG@5 0.048206低于热门基线0.148052。中文独立标签、因果学习增益、移动端和压力未验证。形成性12题由验收整理、答案按教材/Python核验；模型生成题也不充当独立效度标签。普通Wiki关系与章节顺序不自动变成先修。模型输出可能重复或越界，作者需核对来源；本轮索引误称覆盖队列已保留原始结果并校正。确定性Wiki等待点只覆盖一个目标时序，不声称穷举所有队列交错。
