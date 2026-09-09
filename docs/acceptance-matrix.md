# 课题四最终验收矩阵（2026-09-09归档）

[统一提交入口](../SUBMISSION.md) · [完整本轮记录](../demo/FINAL_RUN.md) · [机器汇总](../demo/hello-algo-results.json)。官方要求与工程缺口、研究限制分别记录。**工程/真实教材流程通过；整体算法优势未建立；身份与发布授权未补。**

| 项目 | 已实际验证 | 公开证据 |
| --- | --- | --- |
| 官方设计/原型/有效性方式 | 设计、真实可运行原型、N3/EdNet公开标签评估；保留负结果 | [规则](official/REQUIREMENTS.md)、[设计](learning-graph.md)、[研究](../benchmarks/learning-graph/study/RESULTS.md) |
| 新空库真实教材闭环 | 三节浏览器上传、真实解析/Wiki生成7页、关联/拒识、12题、2掌握1盲点、推荐、导出、删除/清空 | [最终记录](../demo/FINAL_RUN.md)、[导览](../demo/TOUR.md) |
| 真正Wiki后台清空 | 实际UPDATE在清空完成后仍等待；释放/完成/连续读回；旧证据/会话/掌握/推荐ID不恢复，正常Wiki保留 | [完整结果](../demo/evidence/final/wiki-race-final/wiki-race-result.json) |
| 来源/内容/撤权/旧会话 | 正文保持来源使用题目快照；来源移除/原文档删除撤销贡献、旧题404；撤权拒绝读/写/导出/清空 | [生命周期](../demo/evidence/final/lifecycle/lifecycle-result.json)、[权限](../demo/evidence/final/permissions.json) |
| 浏览器可读性 | 修复练习弹窗受面板裁切；Chrome完整视口与连续滚动视口，含原始AX | [修复前后](../demo/FINAL_RUN.md) |
| 最终verify | 干净68a66e50开始/结束同SHA；Go1687（10包）、前端608、i18n11、Python12；主验收失败0/跳过0；构建/站点/资产通过 | [完整日志](../demo/evidence/cleanup-20260909/acceptance.log)、[执行状态](../demo/evidence/cleanup-20260909/status.json) |
| 精简后的对话/记忆回归 | 257通过、0失败、2跳过（原有模型提示词评估未配置，不计通过） | [回归日志](../demo/evidence/cleanup-20260909/chat-memory.log)、[精简说明](learning-graph-cleanup.md) |
| 录屏材料准备 | 三份上传教材+17份原始素材hash一致；12题可执行核验；8–10分钟逐镜头剧本 | [剧本](../demo/RECORDING_SCRIPT.md)、[数据](../demo/recording-data.json) |
| 文档/来源/证据交付 | 59站点文档144链接0坏链、61Mermaid0失败；固定教材hash、公开证据与演示脚本 | [复演](../demo/REPLAY.md)、[证据hash索引](../demo/evidence/index.json) |
| 重启与最终清空 | 9月9日恢复仍generation4且旧证据/会话0；只同步两条新记忆；再次清空generation5、2未知0置信度、证据/会话0 | [最终读回](../demo/evidence/final/final-export-20260909.json) |
| 研究限制 | 无整体优势；无中文独立标签/因果学习增益/移动端/压力验证，不标通过 | [负结果](../benchmarks/learning-graph/study/RESULTS.md) |
| 官方公开提交 | 姓名、GitHub身份、成果URL及推送/最终Tag/正式发送授权尚待用户提供 | [YAML](../submission.yaml)、[邮件草稿](../demo/SUBMISSION_EMAIL.txt) |

最终代码完整SHA：`68a66e50f6fec1b533a44f49ec8a85a3e6186910`。verify于2026-09-09 15:41:10Z–15:47:03Z运行353.658秒，Go1.26.8/Node24.14.1/Python3.13.11/Docker29.7.2。额外对话/记忆回归10.483秒。此前3a9f4013结果作为历史保留；本次清理后已重新验证，录屏剧本为待执行材料，不是新视频。

## 历史验收记录（保留原始时点，已被上表替代）

# 课题四验收矩阵：2026-09-06实际证据

工程流程与公开数据效果分开验收。官方要求设计说明、可运行原型、至少一种有效性验证方式、租户隔离、画像查看/导出/删除；不把真人实验人数或固定接受率当官方硬性标准。**工程专项通过，公开评估已执行，但整体有效性优势未建立。**

| 项目 | 实际结果 | 证据 |
| --- | --- | --- |
| 设计与官方提交格式 | 已更新设计、API、官方version1模板；个人信息和最终SHA/Tag仍占位 | [设计](learning-graph.md)、[submission](../submission.yaml) |
| 真实浏览器闭环 | 关联/拒识→4题正确→85%/70%已掌握→推荐向量；错答→15%/70%盲点；导出、单条删除、清空均实际执行 | [实际演示](../demo/ACTUAL_RUN.md)、[截图](../.local/learning-graph/demo/04-mastered-next.png) |
| 迁移与原型 | PG92、dirty=false；pg_search0.22.2、vector0.8.1；专项迁移测试通过，未重建原型库 | [原型只读查询](../.local/learning-graph/prototype-migration.txt) |
| 后端 | 10个package，1,685条测试/子测试记录通过，失败0、跳过0；生产二进制构建通过 | [整体验收日志](../.local/learning-graph/verification/20260906T100204Z/acceptance.log) |
| 前端 | 608通过/0失败/0跳过；国际化11通过；类型检查和生产构建通过 | 同一整体验收日志 |
| 文档与Python | 59份站点文档/144内部链接，无死链；61幅Mermaid无失败；站点构建通过；Python9通过/0失败/0跳过；资产检查通过 | 同一日志；[最终Python/资产复核](../.local/learning-graph/final-python-assets.log) |
| 权限/幂等/HTTP竞态 | 9组真实检查通过；同租户双用户、跨租户、共享caller归属、撤权、重复答题、旧会话与5轮提交/清空竞态 | [HTTP结果](../.local/learning-graph/live-check/20260906T095527Z/result.json) |
| PG事务竞态 | 独立测试schema内20轮提交/清空并发；race detector通过，Bob数据保留 | [race日志](../.local/learning-graph/concurrency.log) |
| 失效来源/异步返回 | 页引用移除撤销掌握、旧题提交拒绝；记忆删除/过期失效；generation、请求scope、重复提交测试通过 | 后端专项测试与前端learningRequestScope测试；不能外推到主线撤稿队列的全部时序 |
| 知识库切换 | 从列表打开第二个无模型Wiki，独立空画像；最终记忆来源无错误文档按钮 | [切换](../.local/learning-graph/demo/09-kb-switch.txt)、[最终来源](../.local/learning-graph/demo/11-final-memory-source.txt) |
| 合成回归 | 一键verify实际执行并通过，仅作工程确定性诊断 | 整体验收日志中的learning-graph-eval -check |
| 映射实际评估 | RSS-500测试844条；召回0.73647高于精确匹配0.43294，精度0.89943低于0.96335；25条NIL误接受 | [公开结果](../benchmarks/learning-graph/study/RESULTS.md) |
| 掌握度实际评估 | EdNet1,282个独立未来作答/331人；Brier0.250205，未优于0.25先验及0.249232个人Beta基线 | 同上及逐例结果 |
| 推荐实际评估 | EdNet331条未来交互；NDCG@5 0.048206，低于截止时间前开发热门基线0.148052 | 同上，含95%区间和失败案例 |
| 中文课程标签/真人学习增益/移动端/压力 | 未验证，不标通过；输入缺口、尝试过的来源和最小外部数据已列明 | [数据说明](../benchmarks/learning-graph/study/DATA.md)、[限制](learning-graph-handoff.md) |

## 范围与版本

完整入口 `python scripts/learning-graph.py verify` 最终运行目录为 `verification/20260906T100204Z`，status为 `passed_engineering_checks_only`。开始于 `f6a204a3`；运行期间后端/前端未再修改，评估适配器的时间审计修正提交 `a9a70545` 在最后Python阶段之前完成，日志实际为9项。其后再次独立执行Python/资产检查。测试不是整个仓库所有package，而是课题相关服务、repository、database、handler、middleware、router、types、docs及两个评估命令共10包。[机器汇总](../benchmarks/learning-graph/study/results/engineering.json)。

工具版本：Go1.26.8（Linux容器）、Node24.14.1、Python3.13.11、Docker29.7.2；未替换系统Go1.16。生产构建仍有大chunk提示，不把警告当测试失败或移动端性能通过。

公开研究最终路径 `public-study/20260906T100542Z`，宿主SHA/每文件hash补充Linux容器无法解析Windows worktree的Git限制。旧时间无约束开发基线保留，已标为被替代；样本/标签/生产逐例输出不变，审计断言通过。没有把固定fixture或study/development合成数据改名充当真实数据。

## 失败与后续命令

本轮发现的sqlite头文件、3条站点死链、前端可空slug类型、评分选项重置和来源路由问题均已修复；历史失败日志不删除，详见[交接](learning-graph-handoff.md)。没有跳过失败测试或降低断言。

```powershell
python scripts/learning-graph.py status
python scripts/learning-graph.py verify
python scripts/learning-graph.py live-check
python scripts/learning-graph.py public-study
```

所有路径位于课题四worktree；verify只重建专属临时库，live-check只创建本地一次性身份与教材。原型服务healthy仅是可用性信号，不能替代上述证据。未推送、未打Tag、未跑远端CI。此前验收未调用模型；下述真实教材补充使用已授权 DeepSeek。

## 本轮真实教材补充（起点4a2cdf0e）

详细来源、时间线、截图限制和每步结果见[Hello 算法记录](../demo/HELLO_ALGO_RUN.md)。上述旧运行计数保留历史含义，不冒充本轮测试结果。

| 项目 | 本轮实际结果 | 证据（前缀 .local/learning-graph/hello-algo/） |
| --- | --- | --- |
| 真实上传与生成 | 浏览器空库上传三节，真实解析、DeepSeek生成13页；未用种子 | documents-completed.json、generated-before-authoring.json、01/02文本与PNG |
| 可核验练习与状态 | 12答案代码核验；浏览器8对4错；数组/链表85%/70%，栈15%/70%，推荐变化 | practice-validation.json、04/07/08文本与PNG |
| 导出与删除 | 浏览器导出、原数组文档删除、画像清空；最终generation3证据/会话0 | export-complete-before-clear.json、source-delete-after-fix.json、final-export.json |
| Wiki编辑/失效来源 | 浏览器正文v2→v3；作者HTTP移除引用后贡献失效、旧题404 | 06-wiki-edited.txt、wiki-source-edit.json |
| 权限撤销 | 真实教材跨租户共享/撤权；viewer不能编辑；撤权后6类请求403 | permissions.json |
| 在途同步与清空 | 专属PG暂停真实同步读取，先清空再释放，旧generation409且未写回 | sync-race-waiting.json、sync-race-result.json |
| 异步Wiki队列/截图质量 | 首次清空晚于解析，不标并发通过；部分PNG损坏或裁切，AX/HTTP可核对，完整桌面视觉证据仍缺 | async-timeline.log、race-first-attempt/、10-final-cleared.txt |
| 整体算法优势 | 未建立；本轮没有新增独立有效性标签或扩大公开评估 | 原公开RESULTS及上述真实教材记录 |

完整 `python scripts/learning-graph.py verify` 已通过，运行目录 `.local/learning-graph/verification/20260906T113417Z`，基于干净代码提交 `b6da56fe287bd00b24f3ffba47809b6428f8bd77`，运行期间无代码变更，status为 `passed_engineering_checks_only`。10个Go package、1,687条测试/子测试记录通过，失败0、跳过0；前端608、国际化11、Python9全部通过，类型检查/前后端生产构建/资产检查/站点构建通过；59文档144链接无死链、61幅Mermaid无失败。后续仅追加材料与机器汇总，不改被测代码。

[机器汇总](../demo/hello-algo-results.json)，[完整日志](../.local/learning-graph/verification/20260906T113417Z/acceptance.log)，[执行状态](../.local/learning-graph/verification/20260906T113417Z/status.json)。真实教材附加脚本的配题、撤权、在途同步已分别执行，不声称由verify自动运行。
