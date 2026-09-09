# 课题四最终本地交接（2026-09-09）

[SUBMISSION](../SUBMISSION.md)为唯一最新入口，相关代码最终SHA `68a66e50f6fec1b533a44f49ec8a85a3e6186910` 已完成干净同版本全量verify。所有材料、原始截图/AX、JSON、公开完整日志、官方存档均已准备，参见 [验收矩阵](acceptance-matrix.md)、[演示](../demo/TOUR.md)、[新空库复演](../demo/REPLAY.md)。

只操作 `WeKnora-learning-graph` 分支 `codex/rhino-learning-graph`；原工作区及课题三均未修改。本次已移除普通对话闲置学习服务依赖、清理脚本声明，补齐[录屏剧本](../demo/RECORDING_SCRIPT.md)和[备好数据](../demo/recording-data.json)。完整verify：Go1687/前端608/i18n11/Python12通过，主验收失败跳过0；额外对话/记忆257通过、0失败、2项模型评估跳过。此前修复为真实Wiki等待判定、教材脚本参数化/跨平台hash保护、练习弹窗body挂载与可滚动布局。所有旧失败保留并标明不算通过。

后台Wiki竞态通过：清空提交后真实写入仍在锁等待，释放后任务完成，旧画像不恢复，普通Wiki结果保留。9月9日恢复服务未恢复旧画像；补拍只同步明确新增的两条记忆。最终generation5、证据0、会话0、2学习目标未知0置信度；原数组文档已按验收删除。长期记忆独立保留，完整复演需要新空库。

**仅剩用户输入/授权**：真实姓名、GitHub ID、确认成果公开地址；批准推送现有远端的课题四分支、创建`rhino-2026-final-4`指向冻结代码，及是否授权正式发往官方邮箱。尚未推送/上传/打最终Tag/发送。不能从本机用户名或远端用户名猜身份。邮件草稿和YAML已就位，官方无PPT/视频硬要求。

有效性结论不变：无整体算法优势；中文独立标签、因果学习增益、移动端/压力未验证。全部新教材练习和模型问题均为形成性材料。浏览器服务现在可用只是可用性信号，不取代已归档测试。

## 以下为历史交接（保留，不代表当前缺口）

# 课题四交接：实际验证版（2026-09-06）

## 2026-09-06真实教材续做交接

本轮从实际干净提交 `4a2cdf0e` 开始，仍只修改本worktree和 `codex/rhino-learning-graph`，开工检查无其他任务同时写入。新增[Hello 算法三节真实流程](../demo/HELLO_ALGO_RUN.md)，原始材料、hash、日志、浏览器AX/PNG在 `.local/learning-graph/hello-algo/`。账号HelloAlgoDemo、KB `fc326c0e-99f1-4708-b6f3-e28663efc179`；真实上传、解析和模型生成，不用种子。DeepSeek仅用于三节及数组重传，密钥不入Git。

修复：作者接口可更新生成Wiki的练习元数据/引用；summary和作者排除节点不参与画像/推荐，图节点表现一致；来源删除后的旧答题404替代500；上传教材图片改用不可变官方URL。12答案用Python核验，浏览器完成8对4错及状态/推荐变化，导出、原文档删除、Wiki编辑、画像清空均实际执行。HTTP另测撤权、Wiki引用失效和暂停中的真实记忆同步；后者清空generation2→3后返回409、无旧证据/会话写回。

最终画像已清空（generation3、6未知、证据/会话0），长期记忆仍独立保留。重生成数组页尚未重新配题，书籍/重复实体经作者排除；复演需新空库，不能把清空后的同题重答当新证据。首次浏览器清空晚于Wiki完成，不算该队列并发通过；部分PNG采集损坏/裁切，完整AX与JSON留存，未标桌面截图质量或所有Wiki队列时序通过。负有效性结论不变。完整verify在 `verification/20260906T113417Z` 基于干净提交 `b6da56fe` 全部通过：Go1,687、前端608、国际化11、Python9，构建/文档/资产检查通过。最终材料提交不改被测代码，计数与日志见验收矩阵最新补充。

以下内容为此前交接的历史记录。


本轮已按明确授权执行本地构建、工程测试、浏览器闭环、真实HTTP权限/并发检查和公开数据离线评估。没有调用模型、使用用户提供的API key、招募用户、发送消息、推送、创建Tag或运行远端CI。公开结果不支持整体优于合理基线，不能写成学习增益。

## 工作区和版本

- 唯一修改位置：`C:/Users/Zherui/Desktop/WeKnora-learning-graph`，分支 `codex/rhino-learning-graph`。开始时检查其他任务状态，旧课题任务未运行；保留原有worktree，没有抢占或重复检出。
- 实际起点 `9610dca66089ed2d6db4e4429f4fcf0f43651ba4`，工作树干净。fetch后 `origin/main` 仍为 `3d3bb7f6`；merge返回Already up to date，既有合并提交 `07cf8b99` 有效。没有改动原工作区或其他分支。
- 本轮代码提交：`2e761b1c`（闭环、隔离和公开评估）、`93394037`（容器研究的宿主代码溯源）、`f6ed0924`（学习节点类型修复）、`f6a204a3`（记忆来源不走文档预览）。`a9a70545`修复开发基线时间泄漏并补测试。后续材料提交不冒充算法版本，最终正式SHA/Tag仍待用户冻结。
- 主线迁移编号不变：PostgreSQL 0–91，课题92；SQLite 0–13，课题14。本轮没有新增迁移或重建原型库。

## 实际修复

1. 已写好的Wiki可在没有模型配置时打开；默认证据时间线显示拒识和映射来源，不要求先选节点。
2. index导航页不计学习目标、不推荐、不发练习；图谱仍显示普通导航节点。
3. 画像根据有效来源重算：来源引用移除、页归档、记忆过期/删除后不再贡献；历史证据保留审计，失效题目会话拒绝提交。
4. 无题库复述也采用会话和证据原子提交；读画像/导出末尾复核generation，避免跨清空结果。
5. 评分刷新不再清空已选答案；结构化练习使用自己的标题、说明、正确率与提交文案；记忆ID仅显示来源标识，不错误打开文档预览。
6. 专用Go检查镜像补齐sqlite3头文件；修复3处VitePress死链接；一键入口包含public-study与live-check，宿主manifest解决Windows worktree在Linux容器中Git不可解析的溯源缺口。

## 隔离环境

Compose项目 `weknora-learning-graph`；UI18085、API18084、原型PG15484、Redis16384，临时PG15485，仅本机回环。原型库 `weknora_learning_graph` 使用 `paradedb/paradedb:v0.22.2-pg17`；仅验收库 `weknora_learning_graph_test` 会被重建。配置、依赖、私有演示凭据和输出在 `.local/learning-graph/`，不输出密钥，不做全局清理。

## 执行和证据

最新完整状态、通过/失败/跳过计数及路径见 [验收矩阵](acceptance-matrix.md)。版本：Windows宿主、Go1.26.8/Linux容器、Node24.14.1、Python3.13.11、Docker29.7.2。浏览器实际记录见 [ACTUAL_RUN.md](../demo/ACTUAL_RUN.md)；数据、指标、区间和失败案例见 [RESULTS.md](../benchmarks/learning-graph/study/RESULTS.md)。

历史失败记录保留，不能覆盖或当最终通过：

- `verification/20260906T081706Z`：交接前handler的CRLF解析失败，已修复。
- `verification/20260906T090738Z`：生产构建缺sqlite3.h，修复专用检查镜像。
- `verification/20260906T090934Z`：VitePress发现3条死链接，修复后通过。
- `verification/20260906T092722Z`：当时全项通过，但早于后续修复。
- `verification/20260906T095048Z`：排除index后的selectedSlug类型错误，已修复。
- `verification/20260906T095527Z`：全项通过，含608前端测试；最终固定代码运行 `verification/20260906T100204Z` 全项通过（Python9），见验收矩阵。

上述路径统一前缀为 `.local/learning-graph/`。浏览器原始图谱截图 `01-initial.png` 是修复前，不用作最终证据。

## 后续命令

```powershell
cd C:/Users/Zherui/Desktop/WeKnora-learning-graph
python scripts/learning-graph.py status
python scripts/learning-graph.py up
python scripts/learning-graph.py verify
python scripts/learning-graph.py live-check
# 首次需按 DATA.md 下载原始公开归档；已有归档可直接复跑
python scripts/learning-graph.py public-study
# 停止时保留独立原型数据，不删除卷
python scripts/learning-graph.py down
```

## 明确的未完成项和限制

- 中文课程记忆映射、教学推荐适切性没有匹配的独立标签；需要授权课程Wiki/先修图与盲标相关性。现有N3只支持英文实体映射诊断，EdNet只支持后续作答预测及下一交互排序。没有因果学习增益证据。
- 掌握度confidence和阈值仍是工程启发式，未校准；EdNet未建立Brier优势，推荐低于开发热门技能基线。保留负结果，不在测试集上调参。
- 同题版本只记首次作答；新增迁移题需作者发布新版本。形成性练习的答案元数据对作者可见，不能作为防作弊考试。
- 失效来源检查以当前Wiki引用与active记忆为准；没有声称覆盖主线异步Wiki撤稿的每个时序窗口。同代际并发导出并非全库快照；大画像容量/长期压力和移动端适配未全面验证。
- slug重命名不自动继承画像；删除学习画像不删除独立长期记忆。保留最小generation/tombstone以阻止旧任务复活。
- `submission.yaml`遵守官方version1格式，姓名/GitHub身份/公开URL/最终SHA/Tag仍明确占位；不捏造或擅自发布。
