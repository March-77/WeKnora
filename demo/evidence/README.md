# 证据目录说明

此目录随Git提交。入口为 [最终报告](../../submission/课题4_张哲瑞_知识网络与引导式学习最终报告.md) 与 [完整运行记录](../FINAL_RUN.md)，文件清单与SHA256见 [index.json](index.json)。9月6日浏览器验证代码3a9f4013d2fe6f32cd35ba45610fdc08a8918e5b；最新精简代码68a66e50f6fec1b533a44f49ec8a85a3e6186910；脚本/运行版本差异在各运行JSON和FINAL_RUN明确记录。

- `cleanup-20260909/`：干净68a66e50完整verify、普通对话/记忆额外回归与新版镜像重启读回；模型提示词2项跳过单独记录，日志保留全部事件。
- `final/verification/`：此前3a9f4013完整verify事件与结果，运行开始/结束同一干净代码SHA。日志仅去除宿主用户名路径，原日志hash与处理说明在redaction.json；没有移除测试事件或失败。
- `final/wiki-race-first/`：SQL字面量判定不适用于预编译语句的首次失败，不能算通过。
- `final/wiki-race-fixed/`：修正检查器后真实任务首次成功；非干净脚本阶段以记录及后续正式复跑为准。
- `final/wiki-race-final/`：干净fc8410e9上的确定性真实后台任务成功；3a9f4013仅修复前端弹窗，后端/脚本未变。
- `final/lifecycle/`、`permissions.json`：实际三节原文档与Wiki来源/内容/权限边界，包含检查器失败和修正；采用明确形成性版本，不纳入效度标签。
- `final/00–17`：早期真实原图/AX。00空库AX仅差分；05/06/07 fullPage存在重复图块；早期练习图及17图展示已修复的裁切缺陷，不作完整视觉证明。历史失败原图不删除、不重绘。
- `final/18–25`：9月6日最终代码构建后的Chrome原始视口，弹窗上下滚动、弱证据、导出、单条删除、画像清空。
- `final/26–27`：9月9日恢复后新增记忆同步/拒识与最后清空的真实内置浏览器视口。当天Chrome连接不可用，未伪称Chrome截图；单视口没有使用fullPage拼接。26b用于推荐区，关联详情在26c。
- `final/browser-timeline.jsonl`：每次截图当时URL和UTC时间；UI显示的是中国时区/记忆发生时间，不能把旧记忆发生日期当同步时间。
- `history/`：此前提交中的机器汇总，已标历史，不替代最终结果。

图片按实际文件魔数使用.jpg后缀，保持原始字节。JSON删除了空或可能含配置秘密的认证字段名，未改变画像/题目/任务断言；索引同时保存原始对应文件hash，便于核对处理差异。只含明确本地演示账号，账号邮箱为example.test，不含真实参与者或数据库转储。私人登录、模型配置、密钥、令牌、密码不在本包。

教材与其派生内容遵守《Hello算法》作者署名、出处及CC BY-NC-SA 4.0；许可与完整固定来源位于 [textbook](../textbook/manifest.json)。本包不得将来源教材许可改为仓库代码MIT。官方文本为此前用户提供的存档，仅作为要求追溯，不声称公开网络上存在该版本。

附件准备命令（在仓库根目录，补充附件，不代替公开仓库）：

```powershell
git archive --format=zip --output=.local/learning-graph/delivery/topic4-evidence.zip HEAD SUBMISSION.md submission.yaml submission demo docs/learning-graph.md docs/acceptance-matrix.md docs/official benchmarks/learning-graph/study/results benchmarks/learning-graph/study/RESULTS.md benchmarks/learning-graph/study/DATA.md benchmarks/learning-graph/study/PUBLIC_PROTOCOL.md
```

压缩包是补充附件，不是官方要求的公开代码仓库的替代品。归档不包含.local、登录文件、数据库转储或构建二进制。
