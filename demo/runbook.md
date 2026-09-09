# 无模型学习闭环演示

此为保留的合成种子回归流程。最新真实教材录制请用 [RECORDING_SCRIPT](RECORDING_SCRIPT.md)，不得把这里的种子导入步骤用于“上传后真实生成Wiki”的演示。

状态：已实际完成桌面浏览器关联→练习→状态/推荐变化→导出→删除闭环，见 [ACTUAL_RUN.md](ACTUAL_RUN.md)。全部教材和题目为合成演示材料，只证明工程流程，不作为有效性数据。无需配置或调用模型。

## 启动和准备

```bash
python scripts/learning-graph.py prepare
python scripts/learning-graph.py up
```

打开 http://127.0.0.1:18085，注册演示账号并创建一个空知识库，记录地址中的KB UUID。已写好Wiki的库可以直接打开，不要求配置模型；首次创建空库可通过知识库API（参见live-check入口）；种子脚本仅插入已写好的教材和Wiki并启用Wiki索引，不调用文档生成。

```bash
python scripts/learning-graph-seed.py --kb <KB_UUID>
```

种子脚本只连接固定Docker项目中的 `weknora_learning_graph`，拒绝非空KB，事务插入来源文档、页面和先修关系。重复运行需另建空KB，不能覆盖已有内容。检查system/info没有db_migration_error，PG版本92；服务启动不等于迁移已成功。

## 现场顺序

1. 打开知识库Wiki图谱，开启Learning Graph，观察三个unknown节点、来源文档与先修链。
2. 在记忆管理中启用记忆，手工添加主题“检索基础”的active记忆；不要触发模型自动提取。回到图谱点同步，展开证据查看memory_id、映射method、score和不确定性；再同步应幂等。
3. 打开/浏览页面多次，说明点击不代表理解，节点不能仅靠这些信号变绿。演示一个无法关联的记忆，说明拒识保留而不猜测。
4. 开始“检索基础”练习，按教材作答，查看每题依据、覆盖结果、节点状态和“向量索引”的推荐理由。再次提交同版本不会增加置信度。演示账号可故意答错以观察blind_spot；重新学习需独立的新题目版本。
5. 继续下一节点阅读/练习，观察先修满足后出现下一推荐。比较自报掌握与客观证据，展示稍后再看和不感兴趣反馈。
6. 导出画像JSON检查来源和版本；删除一条证据后重算；清空画像后确认图谱恢复unknown。清空前另开会话，之后提交旧会话应失败，不能复活。
7. 使用同租户另一个用户、另一个租户及未授权KB分别尝试读取/导出/删除A的对象；应只能得到本人的数据或拒绝。用共享KB再检查caller tenant没有被所有者tenant替换。人工记录真实结果，失败就保留日志。
8. 普通Wiki不依赖Learning API；接口错误时展示不可用提示，原图谱仍可查看。

UI检查：键盘可完成radio选择，图例文字/形状可分辨状态，窄屏能阅读题目和理由，切换KB/清空时不残留上一个会话。截图或录屏只有在实际演示后归档，不预填结果。

## 后续验收与清理

```bash
python scripts/learning-graph.py verify
python scripts/learning-graph.py live-check
# 原始公开数据准备后，另行执行离线研究：
python scripts/learning-graph.py public-study
python scripts/learning-graph.py down
```

停止命令保留独立原型数据，不删除卷。故障只处理本课题Compose项目，禁止运行原仓库通用down/reset脚本。有效性研究参照 benchmarks/learning-graph/study/PROTOCOL.md；官方submission字段已确定，个人资料与最终SHA/Tag留空待冻结。本轮不推送、不打Tag。
