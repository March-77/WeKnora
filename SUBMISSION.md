# 课题四最终提交入口

**张哲瑞 / March-77 · 知识网络与引导式学习**

评审请先阅读 [最终报告](submission/课题4_张哲瑞_知识网络与引导式学习最终报告.md)。报告集中包含设计、实现范围、公开实验的完整结果与限制、工程验收、复现命令，以及7幅真实运行截图。

## 最终版本

- 仓库：[March-77/WeKnora](https://github.com/March-77/WeKnora)
- 分支：`codex/rhino-learning-graph`
- 最终代码 Tag：`rhino-2026-final-4`
- 完整代码 SHA：`68a66e50f6fec1b533a44f49ec8a85a3e6186910`
- 提交信息：[submission.yaml](submission.yaml)

最终 Tag 固定已验收的代码版本；当前分支随后追加文档和提交信息，未改变功能代码。各项实验、截图与测试保留各自运行版本，不混称同一次验收。邮件由提交人本人发送。

## 必要补充材料

| 材料 | 用途 |
| --- | --- |
| [复演说明](demo/REPLAY.md) | 环境准备、真实新空库流程及故障排查 |
| [验收矩阵](docs/acceptance-matrix.md) | 当前检查结果与日志索引 |
| [公开离线评估](benchmarks/learning-graph/study/RESULTS.md) | 完整统计、负结果、协议、数据和逐例结果入口 |
| [真实运行记录](demo/FINAL_RUN.md) | 原始操作时间线与代码版本 |
| [证据目录](demo/evidence/) | 原图、AX、JSON、成功和失败日志及SHA256索引 |
| [固定教材与许可](demo/textbook/manifest.json) | 三节教材、来源、版本与文件hash |
| [邮件正文](demo/SUBMISSION_EMAIL.txt) | 已填写身份、成果地址和代码版本，供本人发送 |

## 运行与测试

在课题四仓库根目录执行，前置条件详见复演说明：

```powershell
python scripts/learning-graph.py prepare
python scripts/learning-graph.py up
python scripts/learning-graph.py verify
```

浏览器入口为 [本地原型](http://127.0.0.1:18085)。公开数据研究需要先取得许可明确的原始归档，再执行 `python scripts/learning-graph.py public-study`；工程verify不替代有效性研究。

工程及真实教材闭环已验证，公开评估未建立整体算法优势；中文独立标签、因果学习增益、移动端及大画像压力尚未验证。全部限制在最终报告中保留。
