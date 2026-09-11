# 课题三 质量评测基线与成本可观测

作者：张哲瑞（March-77）。腾讯犀牛鸟开源人才培养计划 2026。

## 评审入口

- [最终实战报告](final-report.md)：实现、协议、中英文质量结果、成本耗时、真实截图、失败与验收差距。
- [五分钟演示脚本](demo-script.md)：展示什么、点击什么和简短讲解。
- [证据目录](evidence/)：19 张原始截图、指标与审计 JSON、JUnit 和哈希。
- [受控基线登记](baselines/public-quality-v2-quick-20260910.json)：640 案例、320 原题、10 个条目。
- [提交元数据](https://github.com/March-77/WeKnora/blob/codex/rhino-evalops-cloud-pilot/submission.yaml)：最终 Tag 和完整代码 SHA。按照指引，先固定代码 Tag，再以独立提交填写元数据；请读取此链接或邮件附件中的版本。

已完成真实基线、配对、退化、恢复、Embedding/Wiki 对照和新空数据库复现。配对为 5 pass/5 inconclusive；退化为 8 fail/2 inconclusive。Embedding 索引请求为 140/140/0。Wiki 两组均 7/9 命中，未证明提升。远程定时真实评测和合并阻断尚未验证。详见报告验收矩阵，不能将以上局部结果写成全项通过。

## 不调用模型的核验

从仓库根目录执行，需要 Python 3.11+，不需要第三方包、API Key 或数据库：

```powershell
python docs/evalops/evidence/verify.py
```

该命令检查提交目录内所有材料的 SHA256，并检查基线、配对、退化、缓存和累计请求的关键计数。它核验随包记录，**不代表重新执行模型评测**。

## 编译与专项测试

需要 Go 1.26.x、匹配的 C/C++ 工具链、Node 22、Python 3.11+。Windows cgo 还需要对应的 SQLite/DuckDB/Jieba 原生依赖；环境准备参照仓库 [开发指南](../../website-docs/06-development/01-dev-guide.md)和 [项目 README](../../README_CN.md)。

```powershell
python -m pip install -r scripts/evalops/requirements.txt
npm ci --prefix frontend
python scripts/evalops/suite.py test --output artifacts/evalops-tests
npm run type-check --prefix frontend
npm run build --prefix frontend
```

专项入口清除真实供应商测试开关；Go 模块和 npm 依赖的首次安装可能联网。已有验证记录见 evidence/final-test-counts.json：CLI 981 顶层通过/1 跳过，SDK 15、Python 27、前端 27 通过，前端类型检查/构建通过；后端选中范围 54 通过/3 跳过/1 缺 sh 的环境失败，补齐 PATH 后该项通过。历史测试不冒充本次重新执行。

## 真实评测准备与执行

1. 按项目安装说明构建并启动本提交的后端、前端、PostgreSQL/pgvector 和 Redis。评测使用生产队列与数据库；PostgreSQL 迁移 92–94、SQLite 14–16 为追加版本。先在独立数据库验证升级，不执行破坏性回退。
2. 在独立租户配置固定模型：DeepSeek 官方生成模型（本实验请求 deepseek-v4-flash，thinking disabled，temperature=0）；SiliconFlow BAAI/bge-m3（1024 维）。主基线不启用 Rerank/Judge。保存实际响应 model、日期、价格版本和参数，模型别名可能变化。
3. 设置 WEKNORA_HOST（如 http://127.0.0.1:18086，不附 /api/v1）、WEKNORA_API_KEY、EVALOPS_EMBEDDING_MODEL_ID、EVALOPS_CHAT_MODEL_ID。凭据由本机环境提供，不进入仓库或报告。
4. 在模型价格 API 配置当时价格快照。无价格显示 unpriced，不能解释为免费。下方模型调用命令需要操作者自己的预算 JSON、campaign 文件和已有累计状态库；历史保护额度不是新调用授权。
5. 准备数据。下面以 SciFact 为例；它是纯检索集，验证答案质量还需 CMRC/Hotpot/RGB 等带参考答案的条目。复现实验全集时保留 sources.lock.json 的 10 个条目和原抽样种子，先核实各数据源使用条件。

```powershell
python scripts/evalops/suite.py prepare --profile quick --dataset scifact-en --quality-protocol public-quality-v2 --download --output artifacts/datasets/reproduce-001 --embedding $env:EVALOPS_EMBEDDING_MODEL_ID --generation $env:EVALOPS_CHAT_MODEL_ID
python scripts/evalops/suite.py run --input artifacts/datasets/reproduce-001 --output artifacts/reproduce-001 --establish-baseline --allow-paid --budget <预算JSON> --campaign <本机campaign.json> --stage quick
```

尖括号字段需替换。命令会产生真实调用，首次基线可为 inconclusive；检查结果后再登记比较参考。后续使用新的输入/输出目录和 --baselines <当前数据库中有效的基线映射JSON>。不能把本报告的历史 Run ID 直接用于另一个空数据库。相同数据/模型/价格/配置/指标版本才允许正式配对；不同配置的 Rerank/full 作为独立实验。

## 已完成的干净数据库复现

cloud_reproduce.py 已在两套新空 PostgreSQL/Redis 卷上验证过：第一次 TCP 就绪失败无模型调用；修复等待后第二次 32/32 CMRC 完成，迁移 94，活动资源归零。原命令如下，**需预先准备本机 runtime 二进制、build receipt、锁定数据和预算，不能在任意 clone 后直接照抄**：

```powershell
python scripts/evalops/cloud_reproduce.py --execute --output artifacts/cloud/clean-new --input <锁定的CMRC数据目录> --budget <预算JSON> --campaign <本机campaign.json> --stage quick --database-port 55444 --redis-port 56385 --server-port 18090
```

当前专用启动器含本机 Windows/Jieba 路径，需要按新环境适配；通用产品入口仍按项目 README 构建启动。复现驱动成功表示链路检查通过，新库无比较基线时质量门禁仍为 inconclusive。该环境准备和模型版本漂移是“一条命令复现”的现有限制。

## CI 与已知边界

.github/workflows/evalops.yml 的 PR 和定时任务运行离线专项；云端 E2E 仅 workflow_dispatch 显式开启，依赖隔离 runner、数据库、固定模型、预算与 campaign。远程 CI/required checks 未验证，不声称已经阻断 GitHub 合并。CLI/JUnit 的真实退化失败记录在 evidence/junit/。

Embedding 为进程内 TTL 缓存；Wiki 未观察到命中率提升；full 部分完成；85 题补测响应模型变化而独立报告；大语料取消检查偏晚；未知用量、跳过、失败和未定结果均保留。全部限制和实验数字以最终报告为准。

## 材料组织

评委主读一份 Markdown 报告，视频脚本用于作者录制。精简证据直接随仓库提供，可脱离作者电脑查看。旧阶段文档已在作者本地归档，避免公开入口出现互相矛盾的过时状态；历史 Git 和原始实验文件未覆盖。未发布凭据、数据库、二进制及完整第三方数据集。
