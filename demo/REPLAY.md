# 新空库复演：Hello 算法三节

录屏按 [RECORDING_SCRIPT](RECORDING_SCRIPT.md) 操作；上传文件及可执行答案核验清单已整理为 [recording-data.json](recording-data.json)。本文保留完整环境与边界验收命令。

本流程需要 Docker Desktop（Linux 容器）、Git、Node/npm（本次24.14.1）、Python（本次3.13.11）、网络及一个自行配置的小规模聊天模型。Go由专属1.26检查镜像提供，不要求系统Go。所有命令在此仓库根目录执行；配置、依赖、缓存留在本目录。API固定回环18084，UI18085，勿改成生产服务。

```powershell
python scripts/learning-graph.py prepare
python scripts/learning-graph.py up
python scripts/learning-graph.py verify
```

`prepare`仅创建本地随机配置；`up`构建并启动专属原型；`verify`仅重建15485的临时验收库，不清除15484原型库。首次构建需要下载镜像/npm/Go依赖。停用时 `python scripts/learning-graph.py down`，不要加删除卷参数。不要在共享生产数据库执行验收。

## 从空库开始

1. 在UI注册/登录自己的隔离演示账号，在模型设置添加可用聊天模型。本次使用 `deepseek-chat`，不需要旧账号或私有登录文件。模型调用费用由自己的配置承担，限定三节；本流程不需要embedding。
2. 新建空知识库，启用Wiki，关闭RAG。选择已配置的聊天模型；Wiki粒度focused，提取说明限定数组、链表、栈三种主概念，保留来源与许可；不要将书名/作者设为学习目标。
3. 上传 `demo/textbook/array.md`、`linked_list.md`、`stack.md`。上传确认中为md/markdown选择simple解析引擎（分块2048、重叠80）。确认上传，等三份均为“已完成”，再看Wiki。不能先运行种子脚本。文档AI生成问题是检索辅助/形成性材料，不能作为独立效度标签。
4. 检查生成内容、引用和重复节点。模型产物不保证逐字一致，数量也可变化。本次首次生成7页：3概念、3摘要、index。摘要/index不参与画像；作者排除多余实体。生成索引曾错误声称包含队列小节，须依据实际三节纠正，不能将自动生成内容当无误教材。
5. 从浏览器地址取得**自己的**KB UUID。查看概念页slug（页面编辑/图谱导出或Wiki接口），作为参数传给配题脚本。本次为 `concept/array`、`concept/linked-list`、`concept/stack`；模型可能生成不同slug。

```powershell
$kb = Read-Host '新空库的 KB UUID'
$email = Read-Host '自己的隔离演示邮箱'
python scripts/learning-graph-hello-practice.py --kb $kb --email $email --inputs demo/textbook --output .local/learning-graph/replay --array-slug concept/array --linked-slug concept/linked-list --stack-slug concept/stack
```

密码由无回显提示读取；无需原来的private-auth.json。自动化可显式传 `--auth 本worktree中的本地登录响应JSON` 替代 `--email`，该文件不得提交。所有教材脚本均要求明确 `--kb` 和 `--output`，不隐式读取私有账号路径；配题只修改已经真实生成且引用实际上传文档的页面元数据，执行12个答案核验，不创建Wiki页。

## 浏览器演示操作

开启长期记忆，新增“数组”“栈”和明显无关的“火星气象观测”。回到图谱点“同步记忆”：前两者唯一命中时关联，第三者拒识；若模型生成同名多节点，拒识是预期保守行为，先审核重复节点。关联只应保持未知（约51%掌握度、1%置信度），不能点亮为已掌握。

依次开始数组、链表、栈练习。四题选项的**零基索引**分别为数组 `0,0,1,0`，链表 `0,1,0,0`；栈正确答案为 `0,1,0,0`。演示故意将栈选成 `1,0,1,1`，展示盲点。每题来源和理由见 `practice-validation.json`，也可直接执行发布者Python函数。本次8对4错后数组/链表约85%/70%已掌握，栈约15%/70%盲点，推荐优先栈。数值会受时间衰减及额外证据影响；不将这些人工操作写成学习效果。

点“导出JSON”并保存。开启“全部证据（含拒识）”，删除一条证据，观察状态重算；清空画像后再次同步、刷新/导出，旧证据和旧会话不能恢复。长期记忆是独立设置，清空画像不删除记忆；删除记录保留非正文fingerprint以阻止旧内容写回。清空后的同版本题目也不能绕过该保护重放，完整重复演示应使用新空库，不能不断更换版本刷掌握度。

练习对话框可在自身内容区滚动；桌面截图用浏览器原始视口捕获，不使用fullPage拼接。长题目可以按上半/下半两个连续视口展示，勿拼成不存在的历史状态。

## 真实后台任务运行期间清空

在**尚有非空画像和会话**的演示库中，选择仍存在的stack.md文档ID（文档列表/API的真实ID，不是KB ID），执行：

```powershell
$document = Read-Host 'stack.md 文档 UUID'
python scripts/learning-graph-hello-wiki-race.py --kb $kb --email $email --output .local/learning-graph/replay/wiki-race --linked-slug concept/linked-list --document $document
```

脚本核对专属原型库，对wiki_pages持有有界SHARE锁后提交真实重解析。模型真实提取完成后，Wiki UPDATE被阻塞；检查器按锁的backend PID和pg_blocking_pids关联任务（预编译SQL不包含KB字面量）。清空完成后再次证明同一写入仍等待，然后ROLLBACK释放，等真实文档完成并连续读回。记录任务提交、阻塞、清空、释放、完成、0/5/10秒读回。断言旧证据/会话为空、generation增加、旧推荐ID未恢复、状态未知0置信度、旧会话404/409、正常Wiki仍保留。失败时解锁并输出failed，不算通过。该锁会短时阻塞专属原型内其他Wiki写入，所以复演时不要并行运行其他Wiki生成。不能换到生产库。

## 来源、内容与权限边界

以下使用同一真实三节库；为获得来源撤销前的客观贡献，lifecycle脚本明确使用单独的 `hello-algo-lifecycle-v1` 形成性题目版本，不计入独立效度数据。

```powershell
python scripts/learning-graph-hello-lifecycle.py --kb $kb --email $email --output .local/learning-graph/replay/lifecycle --linked-slug concept/linked-list --phase prepare
# 在浏览器文档列表仅删除本次上传的array.md。
python scripts/learning-graph-hello-lifecycle.py --kb $kb --email $email --output .local/learning-graph/replay/lifecycle --linked-slug concept/linked-list --phase after-browser-delete
python scripts/learning-graph-hello-permissions.py --kb $kb --email $email --output .local/learning-graph/replay/permissions --linked-slug concept/linked-list
```

内容修订保持原来源时使用会话题目快照；来源引用移除撤销掌握贡献、拒绝旧题；恢复来源允许审计旧证据重新生效。原文档删除后来源无效、旧会话被拒。权限脚本只创建本地一次性viewer和直接共享fixture，不发邀请；共享时viewer不能编辑，撤权后读/导出/旧会话/清空均拒绝，finally撤销共享。

旧的记忆HTTP同步竞态另有 `learning-graph-hello-sync-race.py`（相同公共参数），它不能替代Wiki等待点验证。

## 失败排查

- 18084/18085占用：停止此复演，确认端口属于专属项目；不要停止别的项目或随意换到其数据库。
- Docker服务退出：用 `python scripts/learning-graph.py status` 查看，再 `up`；保留卷和账号。模型配置来自当前账号，禁止从其他项目找密钥。
- 文档失败：先核对simple Markdown解析引擎和有效聊天模型，再看专属app日志；分享日志前去除认证头/模型设置。没有模型时先执行verify，真实生成不能标通过。
- 配题找不到slug/来源：确认Wiki已真正完成并审核生成概念，用实际slug参数，不导入种子修补。
- HTTP401：交互重新登录。403：使用自己拥有空库的账号。409：可能是题目首答或清空tombstone，保留原错误，不通过重复写入绕过。
- 等待点超时：检查实际任务是否到达Wiki写入、模型是否报错；只有result.status=passed且waiting_after_clear非空才通过。锁最大空闲240秒，会自动释放；脚本失败也ROLLBACK。
- 教材hash不符：检查Git文件属性，重新检出固定字节；不要更新manifest来迁就损坏输入。`python -m unittest discover -s scripts -p test_learning_graph_*.py` 验证hash和答案。

许可、作者、原始版本、下载与整理时间和每文件SHA256见 `demo/textbook/manifest.json` 与 `raw/LICENSE`。复演无需重新下载；重新下载只能写到新的显式 `--output` 目录，不覆盖固定包。
