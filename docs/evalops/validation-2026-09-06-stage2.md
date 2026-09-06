# 第二阶段执行验证（2026-09-06）

第二阶段已完成80道原始题/160条展开评测；链路检查通过，质量门禁仍inconclusive，另发现数值子串和引用ID污染RGB指标。详见[真实结果报告](real-results-2026-09-06-stage2.md)。没有扩大到640条。

## 实际操作与授权

1. 复核4条修复补测、服务健康、数据库无在途run及清理状态；二进制SHA256与前轮已审阅修复文件一致。
2. 对两个指定账号执行GET /models，只输出存在/鉴权/可用状态；3个固定模型ID可用。服务商凭据没有注入suite或测试进程。
3. 逐项复核10个stage2 bundle的原始hash、80题/160场景及对pilot的前缀嵌套、thinking/temp/max_tokens、Rerank/Judge关闭。没有下载额外数据。
4. 根据用户“开始执行”更新本机campaign授权：增加stage2 ¥40，累计¥53；BEGIN IMMEDIATE内验证旧授权指纹并留history，13笔旧分配和¥11.92总额保持一致。旧SQLite备份与授权JSON归档，不入Git。
5. 用独立租户client.env注入suite/CLI，供应商keys不注入。运行` suite.py run --input artifacts/cloud/datasets/stage2 --output artifacts/cloud/stage2-001 --smoke-only --allow-paid --budget benchmarks/public/cloud/stage2.budget.proposal.json --campaign artifacts/cloud/authorization/campaign.json --stage stage2 --timeout 30m `。JSON示例本身不是授权；有效范围来自本机授权文件及其数据库指纹。
6. 10个run逐个分配上限、提交、等待、导出，suite exit 0；CLI各因inconclusive返回1，执行完整且smoke链路检查通过，不改正式阈值，未生成基线候选。
7. 只读核对160个checkpoint、643次供应商响应、436行账本、同币种预算、10个释放标记和实际向量清理。未重启或补测，没有新增推理请求。
8. 人工抽查发现原指标限制，新增只读review_quality.py与4项回归测试，不改scorer/数据/分数。`suite.py test --check adapters`通过22项（包含此前18项）；无服务代码变动，不重复无关后端/前端构建。

## 保留的状态

| 项目 | 结果 |
|---|---|
| 执行/链路 | 160/160成功；144生成、16纯检索；空查询诊断0 |
| 失败/自动重试/超时 | 均0；provider内部重试未知 |
| 身份/非思考/用量 | 144chat、499embedding响应ID均匹配；chat reasoning缺席，用量齐全 |
| 模型/配置漂移 | 未观察到；mutable alias仍不等于权重锁 |
| 持久化/预算/清理 | 均通过；账本436行、请求预留643/¥30.24；active临时资源/向量均0 |
| 质量门禁 | 10个run全部inconclusive，无配对基线，minimum_pairs=24未降低 |
| 人工质量审阅 | 发现2种评分假阳性与1个无区别反事实标签，未接受正式基线 |
| 忠实度/Judge/官方scorer | 未测，不填通过 |
| quick/full/其他实验 | 未执行 |

供应商计费估价¥0.470378（峰时上界），周日非峰时¥0.235189，实际账单未知。累计含历史为¥0.6075492峰时上界；累计分配¥45.94，¥53保护上限中未分配¥7.06。整个阶段没有清零此前预算，未启用quick范围。

证据与可提交脱敏receipt见真实结果报告。新日志与归档需通过key字节扫描，原始结果文件保持哈希不变；密钥、源数据、运行时日志及数据库均不入Git。完整报告保留失败、inconclusive、未测量和未执行的区别。
