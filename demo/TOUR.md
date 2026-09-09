# 演示导览（约6分钟）

要自己录制新视频，请用 [8–10分钟录屏剧本](RECORDING_SCRIPT.md)（准备、逐镜头点击/讲解、答案提词卡及异常处理）。本文为已有真实截图的观看顺序。

从[统一入口](../SUBMISSION.md)阅读目标与限制，按下列顺序看真实截图。顺序按讲解组织，不伪装成同一次截图时刻：主闭环在9月6日，关联补拍在9月9日，完整时间线见 [browser-timeline.jsonl](evidence/final/browser-timeline.jsonl)。每张原图旁有同名 `.txt` 完整AX；图片可单独打开看原尺寸。未做图片拼接、修饰或历史状态重建。

| 时间 | 讲解与操作 | 可审阅原图/证据 |
| --- | --- | --- |
| 0:00–0:40 | 三节教材、固定hash、来源许可；从空库上传，无预置Wiki | [真实上传确认](evidence/final/01-upload-confirm.jpg)、[三份解析完成](evidence/final/14-chrome-documents-status.jpg)、[来源manifest](textbook/manifest.json) |
| 0:40–1:10 | 真正的模型生成Wiki，概念引用原文，摘要/index是普通图节点 | [生成数组Wiki](evidence/final/12-chrome-generated-wiki.jpg)、[生成原始页](evidence/final/generated-pages.json) |
| 1:10–1:50 | 同步记忆，关联不等于掌握；无关记忆拒识 | [拒识上半](evidence/final/26a-resumed-rejection-top.jpg)、[关联详情](evidence/final/26c-resumed-association-detail.jpg)、[映射JSON](evidence/final/resumed-new-memory-export.json)。这组在9月9日用新增记忆补拍，非旧数据恢复 |
| 1:50–2:40 | 题目有教材/Python依据，4题可滚动完成 | [修复后来源与题目](evidence/final/18-chrome-dialog-fixed-top.jpg)、[四题及提交按钮](evidence/final/19-chrome-dialog-fixed-bottom.jpg)。这是修复后打开的练习预览，未重复记分；首次作答见 [数组结果AX](evidence/final/06-array-result-viewport.txt)、[栈错答AX](evidence/final/09-stack-wrong.txt) |
| 2:40–3:20 | 首次8对4错后两节点已掌握、栈盲点；自报只能形成弱证据 | [2掌握/1盲点](evidence/final/10-chrome-mastered-blindspot.jpg)、[自报仍非掌握](evidence/final/20-chrome-self-report-not-mastery.jpg)、[推荐变化及逐题证据](evidence/final/wiki-race-fixed/wiki-race-before.json) |
| 3:20–4:00 | 导出、单条删除，状态会重新计算 | [浏览器导出成功](evidence/final/23-chrome-export-success.jpg)、[单条删除确认](evidence/final/21-chrome-delete-evidence-confirm.jpg)、[删除后未知](evidence/final/22-chrome-evidence-deleted.jpg) |
| 4:00–4:45 | 删除原文档，旧来源与会话不能继续贡献掌握 | [原文档删除确认](evidence/final/15-chrome-delete-source-confirm.jpg)、[来源/内容/旧会话结果](evidence/final/lifecycle/lifecycle-result.json)、[撤权结果](evidence/final/permissions.json) |
| 4:45–5:30 | 真正Wiki任务暂停中清空、释放后旧画像不恢复，正常Wiki保留 | [确定性任务时间线](evidence/final/wiki-race-final/wiki-race-result.json)、[完成后浏览器](evidence/final/16-chrome-after-real-wiki-clear.jpg)、[最后清空](evidence/final/27-resumed-final-cleared.jpg) |
| 5:30–6:00 | 工程通过不等于教学效果有效；展示负结果与研究限制 | [完整verify](evidence/final/verification/status.json)、[公开有效性报告](../benchmarks/learning-graph/study/RESULTS.md) |

![实际上传三节教材](evidence/final/01-upload-confirm.jpg)

![首次练习后的掌握与盲点](evidence/final/10-chrome-mastered-blindspot.jpg)

![修复后练习可滚动到末题及提交按钮](evidence/final/19-chrome-dialog-fixed-bottom.jpg)

![最终清空状态](evidence/final/27-resumed-final-cleared.jpg)

## 照着操作的讲稿

“本项目将个人证据关联到真实Wiki页。先上传固定的数组、链表、栈三节，等真实解析和模型Wiki任务完成。把数组和栈记忆同步进去；再给一个无关记忆，系统应拒识。关联只说明相关，不说明理解。

配题脚本执行教材Python答案，并把形成性题目元数据附到已有生成页。数组、链表四题全对，栈故意全错，展示掌握/盲点与下一步推荐变化。题目不是独立有效性标签，自报也不能伪装成已掌握。

随后导出画像、删除单条证据，再删除原数组文档。旧来源与旧会话要失效。后台竞态脚本通过数据库等待点证明Wiki任务还在运行：先清空、再释放，连续读回不得恢复旧证据或会话，正常Wiki可以完成。最后展示公开评估负结果：尚未建立整体算法优势。”

实际命令、账号/模型前置条件与失败排查全部在 [REPLAY.md](REPLAY.md)。复演应新建空库，不复用已经清空的同题版本刷分。无可靠短录屏接口，本次用原始截图及AX替代展示，不提供假录屏；官方保存指引没有PPT/视频硬要求。
