# 课题四验收矩阵

所有状态均为**待运行**。官方文档只给开放题方向和底线，不把旧方案的真人实验、人数、接受率或固定演示时长当硬性要求。

| 官方底线/闭环 | 实现与准备 | 后续证据 |
| --- | --- | --- |
| 设计说明 | learning-graph.md 定义节点、证据、数据、边界和评估 | 审阅设计 |
| 可运行原型 | 独立Compose、Wiki overlay、记忆同步、客观题、状态和下一步推荐 | learning-graph.py up + 演示流程 |
| 有效性验证方式 | study/PROTOCOL.md、生产算法研究命令、三类基线、区间和报告模板 | 独立标注与历史答题数据的真实运行结果 |
| 租户隔离和画像管理 | caller tenant/subject/KB全作用域，查看/导出/删除、generation/tombstone | 服务、repository、handler、router测试与双身份演示 |
| 掌握度证据 | 弱信号共同封顶，首次客观题事务，拒绝重复刷分与旧会话 | assessment_test.go、mastery_test.go |
| 迁移 | 主线PG0–91/SQLite0–13完整保留，课题PG92/SQLite14 | 双数据库fresh/up/down与升级测试 |
| 前端 | Wiki图谱、四态、证据来源、推荐理由、客观练习和复述限制 | npm test/type-check/check-i18n/build + 人工浏览器检查 |
| 官方提交格式 | 根目录submission.yaml与example均为version1模板 | 最终冻结后填姓名、URL、完整SHA及Tag |

```bash
python scripts/learning-graph.py prepare
python scripts/learning-graph.py verify
```

此命令在独立临时PG测试库执行专项Go、迁移、前端、文档与回归检查；执行状态写入 `.local/learning-graph/verification/`。依赖见交接文档。所有新增测试代码本轮未运行。

固定fixtures与study/development均为synthetic regression。有效性表只能填写独立数据的离线结果；真人学习增益、真实接受率和因果效果均未检验，也不是本轮要求。完整命令、数据来源/许可/hash、代码版本、逐例结果、区间及失败原因应一并归档，不能用旧提交通过记录代替。
