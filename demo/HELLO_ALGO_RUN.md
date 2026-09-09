# Hello算法真实流程：最终入口

> 2026-09-09分支整理更新：最终代码`68a66e50f6fec1b533a44f49ec8a85a3e6186910`已重新完成干净同版本verify。Go1687/前端608/i18n11/Python12通过；额外对话/记忆257通过、2项模型评估跳过、0失败。新录屏使用[逐镜头剧本](RECORDING_SCRIPT.md)和[已备数据](recording-data.json)，不是复用已删除原文的旧验收库。以下为此前实际运行记录；其版本/截图不改写，最新汇总见[SUBMISSION](../SUBMISSION.md)。


最新完整教材记录为 [FINAL_RUN.md](FINAL_RUN.md)，旧记录保留在下文。固定三节教材与来源/许可/hash在 [textbook/manifest.json](textbook/manifest.json)，新空库参数化复演见 [REPLAY.md](REPLAY.md)，截图与说明见 [TOUR.md](TOUR.md)。

此前代码3a9f4013完整verify已通过（Go1687、前端608、国际化11、Python12，失败0/跳过0）。真实Wiki清空等待点及截图/弹窗缺口已经补齐。最终generation5、2未知、证据/会话0；数组原文档已按验收删除。没有扩大有效性实验或修改负结论。发布/身份仍待确认。

## 以下为此前运行的历史记录

# Hello 算法三节真实导入记录（2026-09-06）

本轮实际完成浏览器上传、解析生成 Wiki、记忆关联、12 次作答、状态与推荐变化、导出、原文档删除及画像清空。权限撤销、Wiki 引用失效和受控并发另用真实 HTTP 检查。**这是工程流程验收，不是独立有效性实验。** 没有使用预置 Wiki 种子替代生成。

## 隔离与来源

唯一工作区 `C:/Users/Zherui/Desktop/WeKnora-learning-graph`，分支 `codex/rhino-learning-graph`，起点 `4a2cdf0e` 干净。开始时检查任务状态，无其他任务在此工作区运行。复用 Compose `weknora-learning-graph`、UI18085/API18084、专属数据库 `weknora_learning_graph`；Go 使用已有 1.26 检查容器。账号 `HelloAlgoDemo`，租户10007，空知识库 `fc326c0e-99f1-4708-b6f3-e28663efc179` 由浏览器创建。

仅下载陈振宇（krahets）与 Hello 算法贡献者的三节正文、所需插图及 Python 示例，保留出处及 **CC BY-NC-SA 4.0** 许可。网页下载遇到429，改取官方仓库不可变版本 `28c1e74c1d3594fca7cc41b78a6bd18b700c5ce9`。初次下载时间 `2026-09-06T10:37:58.733147+00:00`。没有扩展到整本书。

| 文件 | 官方章节 | 整理后 SHA256 |
| --- | --- | --- |
| array.md | [数组](https://www.hello-algo.com/chapter_array_and_linkedlist/array/) | `20fec115ed0bf455138141708cad272845cef1ed7355b1dd8d149b615c959c50` |
| linked_list.md | [链表](https://www.hello-algo.com/chapter_array_and_linkedlist/linked_list/) | `6c55689077074be103a7958c3f2177b787fe7c8cf3285ea5122bb7044771e9ac` |
| stack.md | [栈](https://www.hello-algo.com/chapter_stack_and_queue/stack/) | `6cfeb11116c3ddb5306c3083a4ef9be51941fc0c30ea30f651b6cf0ebe4491ed` |

产物根目录为 `.local/learning-graph/hello-algo/`。`manifest.json` 记录每个原始文件的官方 URL、hash、下载与修改时间及整理步骤，`raw/` 保留原文/代码/图/许可。整理脚本 `scripts/learning-graph-hello-algo.py` 保留 Python 标签页、按 AST 展开源码引用、移除其他语言和交互链接。

初次上传的相对图片路径不能随单个 Markdown 传送，已保存初始三个文件及 manifest 到 `initial-inputs/`；在 `2026-09-06T10:54:44.833720+00:00` 改为官方固定版本图片 URL，同时保留本地图片及 hash。链表/栈已生成页面通过作者接口修正图片路径，浏览器确认栈图加载（naturalWidth1280）；数组删除后重新上传修正版。上表是修正版，不冒充最初上传 hash。

## 真实操作与观察

使用已授权 DeepSeek `deepseek-chat`，只处理三份正文及删除后的数组重传；硅基流动未调用。模型用于 Wiki 提取与总结，不生成独立参考标签。密钥只用于本地隔离模型配置，不进入 Git 或报告。初次真实解析完成后生成13页，包括目录、3份摘要、概念/实体页，原始页面保存在 `generated-pages.json` 和 `generated-before-authoring.json`。

| 操作方式与步骤 | 实际结果 | 根目录下的证据 |
| --- | --- | --- |
| 浏览器创建空库、上传3个 Markdown、等待解析和 Wiki 生成 | 三份文档 completed，任务 pending0；生成内容含正文、Python、出处和许可 | `01-upload.txt/png`、`02-generated-wiki.txt/png`、`documents-completed.json`、`ingest.log` |
| 浏览器启用显式长期记忆，添加“栈”“数组”并同步 | 栈 title_exact，51%/1%仍未知；数组两个同分候选，unmapped 拒识 | `03-memory-before-fix.txt/png` |
| 作者 API 为已生成的3页补充形成性练习；浏览器答数组4题 | 官方函数执行核验；4/4，85%/70%已掌握，推荐随状态改变 | `practice-validation.json`、`04-array-quiz.txt/png` |
| 浏览器导出画像 | 出现导出成功提示；同期 HTTP 保存可审计 JSON | `05-exported.txt/png`、`export-before-invalidation.json` |
| 浏览器删除原数组文档并确认 | 单一来源数组页消失、掌握失效；旧会话原先返回500，修复后404 | `source-delete-before-fix.json`、`source-delete-after-fix.json` |
| 浏览器编辑栈 Wiki 正文并保存 | v2→v3，添加本地核验说明，不改变题目依据 | `06-wiki-edited.txt/png` |
| 浏览器栈4题故意全错、链表4题全对 | 栈15%/70%盲点，链表85%/70%已掌握；推荐显示栈85%缺口 | `07-stack-wrong.txt/png`、`08-linked-correct.txt/png` |
| 再次浏览器导出 | 12次答题（8对4错）；导出共16条证据，含2记忆、2浏览及已失效的历史数组证据 | `export-complete-before-clear.json` |
| 作者 API 清空栈 source_refs 后恢复 | 已有题证据不再贡献；旧会话404；finally恢复原引用 | `wiki-source-edit.json` |
| HTTP 新隔离 viewer、本地共享 fixture、撤销共享 | 未共享403，共享后可读但不能改 Wiki；撤权后读/导出/清空/旧答题均403 | `permissions.json` |
| 浏览器数组重传后清空画像 | generation1→2，删除16条证据；旧会话拒绝；实际清空晚于解析完成 | `async-before-clear.json`、`async-immediately-after-clear.json`、`async-timeline.log`、`09-cleared-during-ingest.txt/png` |
| HTTP 真实记忆同步暂停于数据库读取，清空后释放 | pg_stat_activity证明请求等待；generation2→3；旧同步409，证据/会话均0 | `sync-race-waiting.json`、`sync-race-result.json` |
| 刷新最终浏览器图谱 | 6未知、0掌握、0盲点，证据为空；书籍/重复实体仅作普通图节点 | `10-final-cleared.txt/png`、`final-export.json` |

截图保留原始采集结果，不拼图、不重建历史状态。部分 viewport 切换后的 PNG 有缩放/重复图块，最终截图受窄浏览器面板裁切；不能单独用这些图片证明全部视觉布局。对应完整 AX 文本与服务器导出可核对操作和数值，桌面全尺寸截图质量仍是材料缺口，移动端未标通过。

`09-cleared-during-ingest` 沿用当时意图命名，时间线证明解析在11:17:52Z已完成，清空在11:20:17Z才执行，**不算并发通过**。第一次手动数据库等待也超时，保存在 `race-first-attempt/`，不算通过。最终受控 HTTP 同步竞态在11:26:18Z通过；这覆盖真实在途记忆同步的旧 generation 写回，不代表主线 Wiki/模型队列所有异步时序已测。

## 题目与先修的边界

12题答案来自数组/链表官方 Python 函数与教材中的 Python 栈操作；`scripts/learning-graph-hello-practice.py` 执行核验。这里的12项指12个答案核验，若干答案合在同一 Python assert 中。题目由本次验收整理，用于形成性流程测试，没有独立盲标、独立学习者或效度标签。

本次基础操作题不添加先修边。栈章节包含“基于链表实现”“基于数组实现”，这能支持相应实现的知识依赖，不能证明回答基础 LIFO 题必须先掌握数组或链表；更不能把章节顺序当作先修。生成的普通 Wiki 关系不自动成为 prerequisite_slugs。推荐变化只证明实现响应了证据，不证明推荐教学适切性。

## 修复与复演

1. 学习服务排除 summary 与 `learning.enabled=false`，前端仅为实际学习状态中的节点画状态。作者排除生成的书籍及重复数组实体；重新生成的新页仍需作者审核，不宣称自动去重已解决。
2. Wiki 作者更新接口支持可选 page_metadata/source_refs，未提供字段保留原值，viewer 仍被拒绝；据此为真实生成页配题和修正引用，无需 SQL 写 Wiki 种子。metadata-only 沿用既有 UpdateMeta 语义，不声称获得全版本审计。
3. 来源删除后的仓储 Wiki-not-found 映射为404，避免旧会话500，补后端回归测试。
4. 修正上传材料的相对图片引用，正文和出处保留。

专项测试日志 `fixes-tests.log`，前端 type-check/build 和本地重部署日志 `fixes-deploy.log`。完整 verify 在干净提交 `b6da56fe` 上通过，目录 `verification/20260906T113417Z`（前缀 `.local/learning-graph/`）；Go1,687、前端608、国际化11、Python9，构建/文档/资产均通过。[机器汇总](hello-algo-results.json)与[验收矩阵](../docs/acceptance-matrix.md)可核对。`evidence-index.json` 为非私有原始产物提供hash索引。本轮不重新扩大公开评估；原报告的负结果保持不变。

复演需新空库/新隔离身份，真实上传这三个文件并等待 Wiki。练习/权限/同步竞态脚本是本次 KB 的本地检查器，使用 `.local` 私有 auth，重新使用前需显式调整 KB 和凭据。不要在已清空的原画像上靠重复同步恢复旧证据；不要直接重跑下载/配题脚本覆盖本次留档。数据库锁只允许专属原型库且最终回滚，不操作全局资源。
