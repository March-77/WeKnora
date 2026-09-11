# 知识网络与引导式学习设计

Learning Graph 在现有 Wiki 图谱叠加个人学习证据，串联记忆关联、练习、反馈和下一步推荐。官方课题四的底线是设计说明、可运行原型、一种有效性验证方式、租户隔离和画像查看/导出/删除；不要求真人实验或固定指标。已运行隔离原型、工程检查与公开数据离线评估；实际状态与产物见验收矩阵。公开数据没有建立整体优于合理基线的证据，不能宣称因果学习增益。

## 节点与作用域

学习目标是未归档、非 index、非 summary 且未被作者用 learning.enabled=false 排除的 Wiki page；index/summary仍可作普通图节点，不参与学习统计或练习。节点身份为 `(knowledge_base_id, slug)`；普通 Wiki 链接不是先修关系。先修由教材作者在 `page_metadata.learning.prerequisite_slugs`（兼容 `prerequisites`） 明确指定，schema_version=1。重命名 slug 不自动继承画像，需显式重映射。

个人数据作用域为认证上下文的 `caller_tenant_id + principal.StorageID() + knowledge_base_id`。共享知识库 guard 可改变 Wiki 所有者 tenant，但个人数据仍锚定 caller tenant。路由先验证知识库 Viewer/read 权限；客户端不能指定 tenant/subject 或评分。所有存储查询均带完整作用域。

六类表是 profile、evidence、node_state、recommendation、session 和 evidence_tombstone。证据是事实账本，状态是可重建缓存。PostgreSQL 迁移 92、SQLite 迁移14，主线迁移原样保留，不支持旧课题分支迁移历史。

## 映射与记忆

用户点击同步，服务捕获画像 generation，检查记忆开关，分页读取 active 记忆与常用文档。过期记忆跳过，使用主题或内容匹配 Wiki，但画像只保存来源 ID、消息 ID、映射依据，不复制私人记忆全文。文档亲和度按来源 document ID 映射。同步只读现有记忆，不触发提取、embedding 或付费模型。

| 优先级 | 规则 | 不确定性 |
| --- | --- | --- |
| direct_node | 验证 slug 存在于当前授权且未归档页集合 | 客户端 slug 不构成授权证明 |
| source_ref | 文档 ID 与 Wiki source_refs 相交 | 多页命中只接受唯一 summary，否则拒识 |
| title_exact | 规范化文本与唯一标题/alias 匹配 | 多个精确候选拒识 |
| lexical | 最高词法分至少0.80，领先次高至少0.05 | 分数是相似度，非校准概率 |
| unmapped | 无候选、歧义或低分 | 保留未归类证据，不贡献掌握度 |

映射保存 `mapping_method/score/version`、候选、runner_up_score、拒识和不确定性。来源 fingerprint 跨重映射保持稳定，避免修改节点后绕过删除 tombstone。映射只说明关联，不说明用户已经理解。

## 掌握度

算法 `learning-graph/v2`，映射 `wiki-page-mapping/v1`。证据按半衰期衰减：`effective = min(weight,2) * exp(-ln(2)*age_days/half_life_days)`，未来时间不能放大权重。无证据先验 alpha=beta=1，mastery=0.5，confidence=0。

聚合：alpha=1+正证据量，beta=1+负证据量，mastery=alpha/(alpha+beta)，confidence=1-exp(-(alpha+beta-2)/4)。浏览、点击、来源引用、记忆关联、自报和词法复述的有效正/负贡献分别共同封顶0.30。因此重复弱信号不能单独达到 mastered，也不能冲掉多次错题。

状态：有效量小于0.15为 unknown；mastery至少0.75且confidence至少0.45为 mastered；mastery低于0.40且confidence至少0.45为 blind_spot；其余为 learning。未知节点的0.5是先验，不是“已经学会一半”。权重、衰减、阈值和confidence均为工程假设，待真实历史答题数据校准。

画像与推荐读取时从当前 evidence 和固定本次时刻重算，避免使用旧缓存/旧算法或忽略衰减。删除证据撤销贡献；来源从页面移除、记忆过期或删除后，旧证据保留供审计但不再贡献；旧题目来源失效则拒绝提交。全量导出含证据、当前状态、推荐、会话和最小 tombstone。

## 练习与反馈

Wiki 元数据可声明 `learning.quiz = {version, questions}`。题目含唯一id、prompt、2–8个不同options、从0起的answer、source_ref和rationale；来源必须属于该页 source_refs。会话持久化不可变题目快照，开始响应只返回题干和选项，完成后展示正确答案与依据。客户端提交 answers，不能提交分数或权重。

每题首次作答按确定答案给予正/负1.2，半衰期120天。一个题目版本只计首次证据，重复练习显示当次结果但不覆盖首次记录或增加confidence。客观答题及无题库复述均与证据在数据库事务内完成，锁住 profile，与 clear 串行。缺答、越界、null、未知题目或删除旧会话不产出部分证据。并发重复完成拒绝覆盖响应。

没有题库时提供阅读和要点复述；`feynman-keypoints/v1` 只是确定性关键词覆盖，不能判定理解、否定或事实正确性，按弱证据封顶。题库编辑者可见答案元数据，因此本原型是形成性学习工具，不是防作弊考试。新迁移题需作者明确发布新版本。

## 推荐与图谱展示

候选沿用现有 Wiki 权限；排除归档、屏蔽、缺失/循环/非法先修链。先修必须达到高置信 mastered。六个因素为先修准备度、掌握缺口、图谱连接度、兴趣、难度匹配、新颖性，再用MMR增加分支多样性；保存每个组成项、reason_codes和输入版本。兴趣来自现有记忆，不能提高掌握度。

用户可开始练习、稍后再看、不感兴趣或自报掌握。自报只增加弱证据，稍后/已完成推荐有冷却期，未掌握节点之后可再次推荐。客观答题后返回新状态和下一批推荐，图谱显示unknown、learning、mastered、blind_spot及统计进展，通过文字、形状和颜色共同表达。

## 删除与边界

clear删除证据、状态、推荐、会话，保留最小generation屏障和来源fingerprint tombstone；旧sync或会话不能写回。聊天完成即时写学习证据已移除，以显式sync作为导入边界，避免晚到回答重新捕获代际。长期记忆是独立功能，删除学习画像不删除原始长期记忆；再次显式同步是新的用户操作。

导出/删除入口沿用知识库读权限；权限撤销后接口不再暴露该库内容，后续若需跨已撤权知识库的统一隐私中心应单独扩展。大画像仍同步处理，导出末尾复核 generation，拒绝跨清空代际的混合结果；同代际的并发新增仍不是全库快照。20轮真实PG事务竞态和5轮HTTP竞态已检查，大画像容量仍未压测。

## 实现与验证入口

- [当前交接与启动命令](../submission/课题4_张哲瑞_知识网络与引导式学习最终报告.md)
- [API](api/learning-graph.md)
- [验收矩阵](acceptance-matrix.md)
- [无模型演示流程](../demo/runbook.md)
- [独立标注与有效性协议](../benchmarks/learning-graph/study/PROTOCOL.md)
- [报告模板](../benchmarks/learning-graph/study/REPORT_TEMPLATE.md)

工程一键入口：`python scripts/learning-graph.py verify`。它只执行工程检查和合成回归，不自动执行真实研究。三类研究输入与生产算法比较简单基线，归档数据hash、版本、逐例结果、分层指标、配对区间及局限。独立数据未就绪时不报告效果。

当前公开数据协议与实际负结果：[PUBLIC_PROTOCOL.md](../benchmarks/learning-graph/study/PUBLIC_PROTOCOL.md)、[RESULTS.md](../benchmarks/learning-graph/study/RESULTS.md)。证据时间线默认显示全部记录（含无节点拒识），可切换为选中节点。结构化练习使用独立文案，评分刷新保留已选答案。
