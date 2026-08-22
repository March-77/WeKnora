# Learning Graph 六分钟演示 Runbook

目标是在最终 commit 上，用一次无剪辑演示证明：证据可追溯、掌握度不是 LLM 单分、推荐满足权限和先修、一次检查会改变图谱与下一推荐、用户能导出/删除、不同租户完全隔离。

## 1. 演示边界

- 使用专用合成知识库和两个专用租户账号，不使用真实用户聊天。
- Token 只通过环境变量注入；终端禁止 `set -x`，录屏前清空历史和通知。
- 预置 Wiki page、source refs、先修 metadata 和结构化题；演示主路径不依赖临时在线 LLM 输出。
- `benchmarks/` 的回归 fixture 不是用户实验，演示中不要把 synthetic 指标称为真实效果。
- 若官方 submission schema 或演示要求更新，以最新通知为准。

## 2. 环境准备

从最终 worktree 运行：

```bash
cp demo/env.example /tmp/weknora-lg-demo.env
# 在 /tmp 文件中替换占位符，然后：
set -a
. /tmp/weknora-lg-demo.env
set +a

export LG_API="$LG_BASE_URL/api/v1/knowledgebase/$LG_KB_ID/learning"
```

不要把 `/tmp/weknora-lg-demo.env` 复制回仓库。预演账号要求：

- A：能读目标 KB，预置一段带 source refs 的合成历史；
- B：另一个租户，使用同名 Wiki slug，但没有 A 的学习证据；
- 两个 token 均仅为演示环境短期凭据，演示后撤销。

## 3. T-15 分钟自动 preflight

```bash
git status --short
git rev-parse HEAD
make learning-graph-acceptance
```

`git status` 必须为空。然后确认服务与迁移：

```bash
curl -fsS "$LG_BASE_URL/api/v1/system/info" \
  -H "Authorization: Bearer $LG_TOKEN_A" | jq .
```

人工确认 `data.db_migration_error` 为空，`data.db_version` 等于当前数据库驱动的期望版本，且不含 `dirty`/`failed`。

验证两个身份：

```bash
curl -fsS "$LG_API/profile" -H "Authorization: Bearer $LG_TOKEN_A" | jq .
curl -fsS "$LG_API/profile" -H "Authorization: Bearer $LG_TOKEN_B" | jq .
```

B 不得出现 A 的 node states/evidence。若 B 无权访问 A 的 KB，应稳定返回权限错误；隔离证明可以改用 B 自己租户中的镜像演示 KB。

最后：关闭聊天通知，浏览器缩放 100%，打开 Wiki 图谱与“我的学习画像”，终端准备好本 runbook，不在镜头内显示 token。

## 4. 六分钟主脚本

### 0:00–0:40：未知不是不会

1. 用用户 A 打开 Wiki 图谱。
2. 指出图例：未知、学习中、高置信掌握、关键盲区同时有文字/形状或纹理，不只靠颜色。
3. 点击一个 unknown 节点，展示 `alpha=1, beta=1`、低 confidence 和空证据时间线。

讲述句：系统没有证据时说“未知”，不会把“没看过”当成“不会”。

### 0:40–1:35：同步带来源的证据

触发界面“同步”，或调用：

```bash
curl -fsS -X POST "$LG_API/sync" \
  -H "Authorization: Bearer $LG_TOKEN_A" \
  -H "Content-Type: application/json" \
  -d '{}' | jq .
```

展示：

- 少量节点从 unknown 变为 learning；
- exact source ref、title/alias 或 lexical 的 mapping method/score/version；
- 歧义事件进入 rejected/unclassified，不强配。

### 1:35–2:25：可解释的下一节点

```bash
curl -fsS "$LG_API/recommendations?limit=5" \
  -H "Authorization: Bearer $LG_TOKEN_A" | jq .
```

点击第一条推荐，展示先修就绪、掌握缺口、图重要性、兴趣、难度与新颖度组成项，以及 MMR 后的多分支结果。明确说明权限/归档/屏蔽/未满足先修节点在评分前已被排除。

### 2:25–3:10：开始三分钟检查

在界面点击“开始”，或：

```bash
curl -fsS -X POST "$LG_API/sessions" \
  -H "Authorization: Bearer $LG_TOKEN_A" \
  -H "Content-Type: application/json" \
  -d "{\"node_slug\":\"$LG_NODE_SLUG\"}" | jq .
```

展示短材料的 Wiki/source refs、最多 5 个可追溯关键要点和一项费曼复述检查。材料必须可回溯，不临场生成无出处长文。

### 3:10–4:15：检查题改变后验

完成一段覆盖关键要点的短复述。若走 API：

```bash
curl -fsS -X POST "$LG_API/sessions/$LG_SESSION_ID/complete" \
  -H "Authorization: Bearer $LG_TOKEN_A" \
  -H "Content-Type: application/json" \
  -d '{"explanation":"索引先缩小候选集合，再精排；它不证明来源本身可信。"}' | jq .
```

并排指出：rubric 的命中/缺失要点与 coverage、服务端权重、更新后的 alpha/beta/mastery/confidence、图颜色/纹理和下一推荐同步变化。

### 4:15–4:55：证明系统不迎合

对另一个 learning 节点选择“已掌握”，展示它只增加弱自报证据、不会直接变绿；再展示一条合成错题的强负证据如何使后验和推荐原因改变。

### 4:55–5:35：导出、删除与重算

```bash
curl -fsS "$LG_API/export" \
  -H "Authorization: Bearer $LG_TOKEN_A" -o /tmp/weknora-learning-profile.json
jq '{algorithm_version:.profile.algorithm_version,total:(.evidence|length),generation:.profile.generation}' /tmp/weknora-learning-profile.json

curl -fsS -X DELETE "$LG_API/evidence/$LG_EVIDENCE_ID" \
  -H "Authorization: Bearer $LG_TOKEN_A" | jq .

curl -fsS -X POST "$LG_API/recompute" \
  -H "Authorization: Bearer $LG_TOKEN_A" | jq .
```

刷新节点，指出删除后的状态由剩余证据确定重算；证据不会只从 UI 隐藏。

### 5:35–6:00：租户隔离收尾

切换用户 B/另一个租户，打开同名节点：没有 A 的证据、状态、推荐或导出内容。最后展示 `docs/acceptance-matrix.md` 中隔离、推荐约束和迁移三类自动化证据。

## 5. 失败恢复

| 故障 | 现场动作 | 演示结论是否仍可信 |
| --- | --- | --- |
| sync 重试 | 用同一来源重试，展示 `unchanged` 而非重复 evidence | 是，反而证明幂等 |
| 推荐为空 | 检查 Wiki page 是否 published、先修 metadata 是否成环、调用者 KB 权限 | 修复后重来，不跳过解释 |
| session 已完成 | 创建新的 recommendation/session；不要重复累计旧 session | 是 |
| migration error | 立即停止演示；检查 system info/`schema_migrations`，禁止把进程启动当成功 | 否，先修复 |
| 在线模型不可用 | 使用预置结构化题与固定材料；不伪造实时模型结果 | 是 |
| 浏览器布局异常 | 切到备用浏览器配置或备用录屏，记录实际原因 | 视情况 |

重置演示画像：

```bash
curl -fsS -X DELETE "$LG_API/profile" \
  -H "Authorization: Bearer $LG_TOKEN_A" | jq .
```

重置后再次读取 profile，证据必须为空且全部可见节点回到 unknown；清空前已启动的任务即使随后完成，也不能恢复旧 evidence。

## 6. 演示后归档

保存到仓库外的提交材料目录：

- 最终 commit SHA 与 tag；
- `make learning-graph-acceptance` 完整日志；
- `/system/info` 中脱敏后的版本与 migration 状态；
- 无剪辑录屏及 SHA256；
- evaluator 原始 per-case 输出和 fixture SHA256；
- 真实研究报告（若已完成）及局限。

删除 `/tmp/weknora-lg-demo.env`、导出 JSON 和短期 token，并撤销两个演示账号凭据。
