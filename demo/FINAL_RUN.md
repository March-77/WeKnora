# 本轮最终真实运行（2026-09-06，09-09完成归档）

> 本文保留9月6日/9日真实浏览器与后台验收。后续68a66e50分支精简、完整复验与录制材料见[提交入口](../SUBMISSION.md)；不声称本文截图在新代码上重新拍摄。

本记录替代旧文档中“Wiki并发未覆盖、截图质量缺口”的当前状态；历史失败仍保留。完整入口：[SUBMISSION](../SUBMISSION.md)。本轮从干净7cc2f5aa开始，仅操作指定worktree与专属Docker项目；新空库UUID为 `e00bdb3e-69ee-4728-aaf3-d8a4ec753af0`。身份为明确的本地演示账号，不是受试者。

## 真实三节闭环

2026-09-06 13:25:22Z浏览器确认上传3个固定Markdown；实际解析/Wiki使用隔离账号已配置deepseek-chat。3份completed，首次生成7页：数组、链表、栈、3摘要、index。生成原始页在 [generated-pages.json](evidence/final/generated-pages.json)，配题前副本在 [generated-before-authoring.json](evidence/final/generated-before-authoring.json)；未写入Wiki种子。

14:04–14:13Z：浏览器同步数组/栈记忆并加入火星气象拒识样例；关联仍未知。浏览器数组4对、链表4对、栈4错：前两者85%掌握度/70%置信度，栈15%/70%盲点，推荐栈缺口85%。随后点击浏览器导出。原始AX、题目及15条证据快照可互相核对：[初次练习核验](evidence/final/practice-validation.json)、[清空前导出](evidence/final/wiki-race-fixed/wiki-race-before.json)、[桌面状态截图](evidence/final/10-chrome-mastered-blindspot.jpg)。三条记忆+12条练习，不是15名学习者。

题目只作形成性流程材料，答案由固定来源Python核验。模型自动生成问题也不作为独立标签。基础LIFO题没有经证实先修，元数据先修数组为空；Wiki普通链接不是先修。

## 真正运行中的Wiki任务清空

第一次检查器用KB字面量匹配SQL，实际UPDATE采用参数占位符，未识别等待而超时失败；未清空，未算通过。证据：[首次失败](evidence/final/wiki-race-first/wiki-race-result.json)。检查器改为使用持锁backend PID与pg_blocking_pids关联；不是延时猜测，也不是替换模型响应。

修正后第一次真实通过：14:17:13Z开始，14:18:02Z清空时真实Wiki UPDATE仍等待；15条旧证据和5会话清除，任务随后完成，正常7页Wiki保留。来源/删除检查后，在干净提交fc8410e9又完整复跑：

| UTC时间 | 真实事件 |
| --- | --- |
| 14:24:00.293180 | 提交stack.md重解析，SHARE等待点已持有 |
| 14:24:48.133249 | 观测真实Wiki UPDATE等待RowExclusiveLock，阻塞PID对应持锁事务 |
| 14:24:48.133267 | 提交画像清空 |
| 14:24:48.141565 | 清空HTTP返回提交完成；再次确认同一worker仍等待 |
| 14:24:48.529409 | ROLLBACK释放等待点 |
| 14:25:00.842149 | 文档连续3次读为completed |
| 14:25:00/05/15 | 连续导出证据0、会话0、未知0置信度，旧推荐ID未恢复 |

[最终竞态完整结果](evidence/final/wiki-race-final/wiki-race-result.json)、[worker日志节选](evidence/final/wiki-worker-selected.log)、[清空后真实浏览器](evidence/final/16-chrome-after-real-wiki-clear.jpg)。此时数组已按验收删除，所以正常Wiki剩5页、2学习目标。新生成的未知节点推荐允许出现；禁止的是旧画像/旧推荐记录恢复。旧会话提交404。仅覆盖这个确定性真实时序，不宣称穷举。

## 失效来源和权限

[生命周期结果](evidence/final/lifecycle/lifecycle-result.json)：在独立 `hello-algo-lifecycle-v1` 形成性修订上测试；内容修改保持来源时，题目答案使用原会话快照。移除数组source_refs后，既有证据保留审计但掌握贡献归零、旧会话404；恢复来源后贡献可重算。浏览器14:23:09Z确认删除原array.md，之后旧会话404、掌握贡献消失。没有用删Wiki替代删原文档。

清空后试图写回旧题版本曾409，保留失败；这体现删除fingerprint保护，后续生命周期修订被明确标注，未计入有效性标签。首次脚本对响应外层data误读导致KeyError，修正后读取实际响应，未改变业务断言。

[权限结果](evidence/final/permissions.json)：未共享跨租户拒绝；本地直接共享fixture下viewer可读但不能写Wiki，撤权后读/导出/旧会话/清空拒绝。没有发送邀请或消息。最终verify还覆盖同租户用户隔离、事务与旧generation等后端测试。

模型索引曾将队列误写成第四个上传小节；[原文](evidence/final/lifecycle/index-before-correction.json)和[作者修正](evidence/final/lifecycle/index-after-correction.json)保留。模型内容需要审核，不能据“生成成功”推导来源正确或效果有效。

## 截图缺陷修复与最终验证

旧IAB fullPage截图有重复图块/缩放，改为真实Chrome原始视口。Chrome又暴露实际弹窗被380px学习面板裁切：[修复前原图](evidence/final/17-chrome-source-exercise.jpg)、[DOM证据](evidence/final/dialog-before-fix.json)。面板backdrop-filter形成包含块，而TDesign未指定attach不会Teleport；最终代码将练习弹窗挂载body并限制90vh内滚动。修复后来源、四题、取消/提交均可在连续视口查看：[上](evidence/final/18-chrome-dialog-fixed-top.jpg)、[下](evidence/final/19-chrome-dialog-fixed-bottom.jpg)。截图不裁切重建、不拼接。修复后展示是新打开的未提交练习，不能冒充14:06的历史作答。

浏览器随后新增自报证据（仅56%/6%学习中，未当作掌握），单条删除后恢复未知；再次新增链表自报，导出成功，然后清空，读回generation4证据/会话0。后续为补全清晰的关联/拒识截图，显式新增链表和南极企鹅测试记忆；9月9日恢复后确认generation4仍空；同步仅产生这2条新增记忆，链表51%/1%未知、无关记忆unmapped拒识。再次清空后generation5证据/会话0、2节点未知0置信度，见 [最终读回](evidence/final/final-export-20260909.json)。同步与最终清空另以26号后截图/JSON记录，不是旧任务恢复，也未增加模型调用。

当时的代码SHA `3a9f4013d2fe6f32cd35ba45610fdc08a8918e5b` 完整verify通过，时间14:28:50Z–14:32:44Z，开始/结束干净同SHA；Go1687/前端608/i18n11/Python12，失败跳过均0。完整日志已纳入 [verification](evidence/final/verification/)。编译仍提示大chunk，这是已知构建警告，未宣称移动端性能通过。

## 证据使用

本目录原图/AX与JSON均有仓库相对路径和hash索引。早期扩展名为PNG但字节实际JPEG，交付副本按真实格式改名.jpg，字节不变。00空库AX仅差分、05/06/07 fullPage重复图块、早期练习边缘裁切均标为历史失败，不选作完整桌面证明；观看以[导览](../submission/课题4_张哲瑞_知识网络与引导式学习最终报告.md)中的原图为准。无可靠录屏接口，本次未制作视频；官方存档也未要求，使用截图和复演说明。

公开研究结论原样保留：无整体算法优势、无中文独立标签/因果学习增益/移动端/压力验证。所有浏览器与模型记录都属于流程验收。
