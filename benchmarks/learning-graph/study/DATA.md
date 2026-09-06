# 实际数据与复现

本目录不分发原始答题记录。数据、依赖及逐例结果保存在 worktree 的
`.local/learning-graph/`，不写其他工作区。所有输入只用公开数据原始标签。

## EdNet

- 发布者：Riiid；Choi et al., EdNet: A Large-Scale Hierarchical Dataset in Education。
- 原始说明和许可：[发布仓库](https://github.com/riiid/ednet)，CC BY-NC 4.0，研究用途。
- 原始链接：KT1 `https://bit.ly/ednet_kt1`，Contents `https://bit.ly/ednet-content`。
- 本轮实际重定向：Google Drive 文件 `1AmGcOs5U31wIIqvthn9ARqJMrMTFTcaw`、
  `117aYJAWG3GU48suS66NPaB82HwFj6xWS`。分别保存为 `public-data/EdNet-KT1.zip`
  和 `public-data/contents.zip`，解压后问题表位于 `public-data/contents/contents/questions.csv`。
- KT1 原始归档含 784,309 名学习者文件；按固定 hash 选择 1,000 名，不按结果或活跃度筛选。
- 只分析单个专家知识点标签的题目，不能把多个标签随意压成一个知识点。
- 数据没有可验证的中文知识点标题、先修关系、阅读推荐独立相关性标签或实验随机分配。
  推荐评估因此明确限定为下一条留出交互排序。

## N3 RSS-500

- 发布者 AKSW，[N3 collection](https://github.com/AKSW/n3-collection)，CC BY-NC-SA 4.0。
- 固定 Git 版本 `c136acb69b9b43555ec1b863c9a2956904581fcc`。
- 下载 [RSS-500.ttl](https://raw.githubusercontent.com/AKSW/n3-collection/c136acb69b9b43555ec1b863c9a2956904581fcc/RSS-500.ttl)，
  保存到 `.local/learning-graph/public-data/RSS-500.ttl`。
- 原始 500 句、1,000 个 mention。原始 `itsrdf:taIdentRef` 为参考标签，
  `http://aksw.org/notInWiki/` 为拒识，不把代理判断当标签。
- 将源文件少量 `dbpedia.org/page/` URI 规范成等价 `dbpedia.org/resource/`，
  用资源名解码标题，不导入测试 mention 作为别名。
- 保留原始上下文和重复 mention 的连通群组，再拆分与 bootstrap。
- 这是英文实体提及映射的离线诊断，不能外推到中文学习记忆关联。

## 执行

下载、转换和冻结规则详见 [PUBLIC_PROTOCOL.md](PUBLIC_PROTOCOL.md)。首次运行研究会把
rdflib 7.1.4 安装到独立 worktree 内。Python 使用标准库处理 EdNet。

```powershell
cd C:/Users/Zherui/Desktop/WeKnora-learning-graph
python scripts/learning-graph.py public-study
```

入口检查上述原始文件，生成新的时间戳目录（拒绝覆盖已有报告），先转换并记录 SHA256，
再依次运行 development、冻结 test 和配对区间。Go 1.26 使用专用容器。
工程总入口 `verify` 不下载或执行真实研究。

已尝试但没有采用：MPI KORE50 下载 403、Yovisto 镜像 502、KIT KORE50-DYWC 404；
AIDA CoNLL 需要原始 Reuters 授权，不绕过许可；ASSISTments 此次未找到同等明确的许可
与版本链，未用来源不明的镜像替代。没有招募用户或发送外部消息。

所需的最小外部补充：若要证明**中文课程记忆关联**与**教学推荐适切性**，需获得授权的
课程 Wiki/先修图，以及不看算法输出的独立关联/拒识和推荐相关性标签；若要证明学习增益，
还需适当实验设计及独立迁移测验。当前公开数据结果不证明这些目标。
