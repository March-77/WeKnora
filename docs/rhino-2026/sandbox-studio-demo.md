# Sandbox Studio 六分钟演示脚本

| 时间 | 操作 | 验证点 |
| --- | --- | --- |
| 0:00–0:40 | 在空间设置展示 Cube、E2B 和 Studio 有限配额 | 双后端配置、硬限制与租户限制 |
| 0:40–1:30 | 从聊天会话打开 Studio，运行 `pwd`、UTF-8 输出、resize、Ctrl-C | output root、xterm、信号与退出语义 |
| 1:30–2:10 | 断网后恢复，展示 replay；切到双栏比较 Cube/E2B | UUID 逻辑终端、seq 去重、统一协议 |
| 2:10–3:20 | 让 Agent 调用 presentation-generator 生成三页方案 PPT | Agent 技能 stdout 实时进入同一 Studio；PPTX/manifest/thumbnail 原子出现 |
| 3:20–4:10 | 预览 PPTX、XLSX、HTML；强制 PPT renderer 失败看缩略图 | 安全预览、XLSX 上限、PPT fallback |
| 4:10–4:50 | 上传、mkdir、rename、删除；演示 `../` 与 symlink escape 被拒 | 服务端路径裁决与配额 |
| 4:50–5:30 | 打开审计，触发 idle/resource 终止 | 命令脱敏、资源峰值、exit reason 一致 |
| 5:30–6:00 | 展示 Cube/E2B conformance 与 raw benchmark JSON | 可复现证据，无模拟冒充实测 |

演示前准备两个拥有者 session，分别固定 Cube/E2B config；清空浏览器控制台；确认模板版本一致。结束后在 provider 控制面确认演示创建的 sandbox 已回收，并把截图、测试输出和 benchmark JSON 放入 `evidence/`。
