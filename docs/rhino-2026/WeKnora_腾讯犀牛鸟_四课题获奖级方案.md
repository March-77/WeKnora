# WeKnora × 腾讯犀牛鸟 2026：四课题获奖导向方案

> 版本：V1.0（2026-08-21）  
> 依据：《WeKnora 腾讯犀牛鸟课题实战流程指引 2026》《WeKnora 开源实战课题》及当前 WeKnora 主仓代码基线  
> 定位：不是功能清单，而是“可交付、可验证、可演示、可复用”的参赛实施蓝图

## 一、先给结论

四个课题都能做出优秀作品，但“拿奖”不取决于功能数量，而取决于以下闭环是否完整：

1. 官方硬验收项全部有自动化证据，不靠口头解释。
2. 方案建立在 WeKnora 现有代码上，改动边界清晰，可被社区合并和长期维护。
3. 有可信的安全、性能或效果对照实验。
4. 5～7 分钟内完成一次无剪辑演示，失败路径也能现场复现。
5. 提供模板、文档、测试夹具或数据集，让其他开发者可复用成果。

| 课题 | 建议作品名 | 最强获奖点 | 完成风险 | 更适合的团队 |
|---|---|---|---|---|
| 1. 扩展能力插件框架 | **KnoraPlug** | 真正做到外部仓插件零改主仓接入，并用运行时强制权限证明安全边界 | 中高 | Go、云原生、平台架构、安全 |
| 2. 可视化沙箱工作台 | **Sandbox Studio** | 终端、文件、制品预览、审计形成完整 Agent 工作闭环 | 高 | 前后端全栈、容器、实时通信 |
| 3. 评测基线与成本可观测 | **EvalOps** | 从“能跑评测”升级为可复现、能阻断回归、能核算真实成本的工程系统 | 中 | 后端、数据、测试工程、LLM Infra |
| 4. 知识网络与引导学习 | **Learning Graph** | 用证据化掌握度替代 LLM 主观打分，形成可解释的下一知识点推荐 | 中高 | 算法、产品、可视化、实验设计 |

如果每人最多选择两个课题，综合获奖概率和工期，优先建议：

- **通用最优组合：课题 3 + 课题 4。** 一个体现工程硬实力，一个体现产品创新和研究价值，叙事互补。
- **后端/云原生强队：课题 1 + 课题 3。** 两项都能用自动化测试和性能数字形成强证据。
- **前端/产品强队：课题 2 + 课题 4。** 现场演示效果最好，但必须严格控制课题 2 的范围。

以上排序是根据官方验收强度、当前代码基础和截至 9 月 12 日的可交付性推断，不代表官方评分排序。

## 二、统一的“获奖交付法”

每个课题都按四层交付，避免最后只剩一段功能演示：

| 层级 | 必须留下的证据 | 评委感知 |
|---|---|---|
| 产品层 | 一条完整用户路径、错误提示、空状态、可解释结果 | “不是 Demo 拼图，可以真实使用” |
| 工程层 | 数据模型、接口、迁移、测试、兼容和回滚设计 | “能合入主仓、能长期维护” |
| 可信层 | 权限隔离、租户隔离、审计、资源限制或统计显著性 | “关键结论经得起追问” |
| 社区层 | README、模板、示例、契约测试、一键运行命令 | “能产生开源影响，而非一次性参赛代码” |

统一保留三套验收材料：

- `docs/acceptance-matrix.md`：官方每一条验收要求对应命令、测试、截图和结果文件。
- `benchmarks/`：固定数据集、运行配置、原始结果和前后对比，不只放一张截图。
- `demo/runbook.md`：逐分钟演示脚本、预置数据、异常恢复和备用录屏说明。

所有下文中的数值均为**建议目标值**，最终提交必须用真实测试结果替换，不能把目标写成已达成事实。

---

## 三、课题一：KnoraPlug——可信扩展能力插件框架

### 3.1 一句话方案

以“**进程外 gRPC 契约 + OCI 容器运行时隔离 + 统一插件注册中心**”为主路线，把当前编译期注册的数据源、解析器等能力收口到一致生命周期；用 GitHub 数据源插件证明外部仓、零改主仓、增量同步和网络权限强制生效。

### 3.2 为什么这条路线有获奖潜力

当前仓库已经存在多类注册器，但数据源仍在容器初始化中逐一编译注册，文档解析、Web Search、模型等也各有自己的注册方式。真正有价值的成果不是再加一个 `interface`，而是解决四个难题：

- 外部代码如何在不进入主仓的情况下被发现和升级。
- 不可信插件如何被限制网络、文件、密钥和资源权限。
- 内置能力如何平滑迁移，避免一次性重构全部业务。
- 插件契约如何版本化，使第三方作者按文档即可开发。

![课题一总体架构](assets/topic-1-architecture.drawio.png)

可编辑源文件：[四课题架构图](assets/WeKnora_四课题方案架构.drawio)

### 3.3 技术路线

#### A. 统一契约，不强行统一业务语义

新增 `internal/extension` 核心层，负责发现、安装、启动、停止、健康检查、权限和审计；各类能力保留自己的领域接口：

- `DatasourcePlugin`：验证配置、枚举资源、全量同步、增量同步。
- `ParserPlugin`：声明支持格式并执行解析。
- `SearchPlugin`：搜索、健康检查、速率限制信息。
- 后续可扩展 `ModelPlugin`，但不作为首版硬目标。

内置能力通过 `BuiltinAdapter` 接入统一注册中心，先统一管理面和调用面，不要求第一阶段全部进程外化。

#### B. 版本化插件描述文件

建议使用 `plugin.yaml`：

```yaml
apiVersion: weknora.io/plugin/v1alpha1
kind: DatasourcePlugin
metadata:
  id: io.weknora.github
  name: GitHub Datasource
  version: 0.1.0
spec:
  protocol: grpc
  image: ghcr.io/example/weknora-github-plugin@sha256:...
  entrypoint: /plugin/server
  compatibility:
    weknora: ">=0.7.0 <0.9.0"
  permissions:
    network:
      mode: allowlist
      hosts: [api.github.com]
    filesystem:
      read: []
      write: [/workspace/state]
    secrets: [github_token]
  resources:
    cpu: "0.5"
    memory: 256Mi
    timeout: 60s
  configSchema: schemas/config.schema.json
```

必须验证：ID 唯一性、语义版本、API 兼容范围、镜像 digest、JSON Schema、权限合法性和资源上限。密钥仅以临时句柄或环境注入方式交给插件，不回传明文。

#### C. 进程外协议与生命周期

定义 `api/plugin/v1` gRPC 协议：

1. `GetInfo`：能力、协议版本、配置 Schema。
2. `ValidateConfig`：配置校验，但不得持久化秘密。
3. `Start/Stop/Health`：状态机 `installed → starting → running → degraded/stopped`。
4. `FullSync/IncrementalSync`：使用流式消息返回资源和 checkpoint。
5. `GetMetrics`：同步数量、失败数、耗时和限流状态。

注册中心持久化 `plugin_catalog`、`plugin_instances`、`plugin_events`，实例更新采用先健康检查、后切流的滚动切换；失败自动回到上一 digest。

#### D. 权限必须“真阻断”

`network: none` 不能只写在 manifest 中。运行时使用容器网络命名空间强制断网；allowlist 模式通过受控 egress proxy 只允许解析后的目标主机，并记录允许/拒绝事件。同步落实：

- 非 root 用户、只读根文件系统、最小 Linux capabilities。
- cgroup CPU/内存限制、调用超时、输出大小限制。
- 工作目录单独挂载，禁止挂载主仓和宿主 Docker Socket。
- 镜像固定 digest；加分项是签名验证和 SBOM。
- 所有安装、启停、配置变更、权限拒绝进入不可变审计日志。

验收时准备一个恶意夹具插件：manifest 声明 `network: none`，内部主动访问公网。演示应看到请求真实失败，并在审计页出现拒绝记录。

#### E. GitHub 示例插件与增量同步

单独建立示例仓 `weknora-plugin-github`，主仓中不写任何 GitHub 特判。同步策略：

- 首次读取 Git tree 和 blob SHA，生成 `path → blobSHA` checkpoint。
- 后续比较 tree SHA，只拉取变更 blob；删除文件生成 tombstone。
- 使用 ETag、速率限制和指数退避。
- checkpoint 只有在本批数据全部提交成功后原子更新。

自动验收夹具固定三步：全量导入 10 个文件；只修改 1 个文件；再次同步后断言“仅 1 个文件重新抓取/解析/索引，其余 9 个未处理”。

### 3.4 MVP、冲奖项与非目标

| 范围 | 内容 |
|---|---|
| 必须完成 | Datasource 插件契约、外部发现、生命周期、GitHub 示例、网络强制隔离、增量同步、模板和契约测试 |
| 冲奖加分 | 签名/SBOM、热升级回滚、插件市场页、Parser 示例插件、指标面板 |
| 明确不做 | 任意语言插件内嵌加载、完整商业插件市场、首版迁移所有内置能力 |

### 3.5 量化验收指标

| 指标 | 目标及证据 |
|---|---|
| 零改主仓接入 | 清洁主仓 commit 上，仅安装外部插件即可完成同步；记录前后 `git diff` 为零 |
| 权限隔离 | 网络禁用、越界文件访问、超内存/超时四类恶意用例 100% 被阻断并审计 |
| 增量同步 | 10 文件中改 1 个，二次同步只处理 1 个；以调用计数和索引事件证明 |
| 兼容性 | 当前版、一个兼容旧协议夹具、一个不兼容协议夹具均有确定结果 |
| 开发体验 | 未参与开发者仅按文档在 60 分钟内完成最小插件并通过契约测试 |

### 3.6 5 分钟演示脚本

1. 展示主仓无 GitHub 插件代码，安装外部仓发布的固定 digest。
2. 管理页读取 manifest 和配置 Schema，启动后健康状态变绿。
3. 同步示例仓并在知识库检索到内容。
4. 修改一个文件后二次同步，展示仅一个资源被重新处理。
5. 安装恶意 `network: none` 夹具，现场看到公网访问失败和审计记录。
6. 最后展示第三方开发模板、契约测试和版本不兼容提示。

### 3.7 排期与风险

| 日期 | 里程碑 |
|---|---|
| 8/21～8/24 | 冻结协议、manifest、状态机；打通内置 adapter 与外部 mock 插件 |
| 8/25～8/29 | OCI runner、权限、审计、插件管理 API |
| 8/30～9/3 | GitHub 插件、checkpoint、契约测试；形成中期 Demo |
| 9/4 | 中期材料：架构、外部加载、首轮安全用例、后续计划 |
| 9/5～9/8 | 增量测试、异常恢复、SDK/模板、文档 |
| 9/9～9/10 | 全量验收、性能测试、录制备用 Demo |
| 9/11～9/12 | 冻结、打 tag、生成提交信息并提前发送 |

最大风险是容器网络 allowlist 在不同开发环境表现不一致。降级策略是：硬验收只承诺 Docker/Linux runner，并在 CI 中运行；本地 macOS 仅作为客户端。第二风险是改造范围过大，因此第一版只把数据源做成完整垂直样板，其他能力只接统一注册视图。

---

## 四、课题二：Sandbox Studio——可视化安全沙箱工作台

### 4.1 一句话方案

在现有 Local/Docker/Cube/E2B 沙箱和制品收集能力上，增加统一 PTY 流协议、受控文件工作区和隔离预览器，打通“Agent 运行命令 → 实时观察 → 操作文件 → 无下载预览制品 → 全程审计”的完整闭环。

![课题二总体架构](assets/topic-2-architecture.drawio.png)

### 4.2 获奖切入点

课题宽度很大，最容易陷入“每个功能都有，但每个都不可靠”。应把作品中心定义为：**同一份前端和协议，在至少两个远程后端上呈现一致、可恢复、可审计的交互体验**。现场同时证明租户隔离、路径拒绝、iframe 隔离和资源自动终止，比增加更多按钮更有说服力。

### 4.3 技术设计

#### A. 在现有接口旁增加可选 PTY 能力

不破坏当前 `RemoteSandboxClient` 文件与一次性执行接口，新增能力接口：

```go
type TerminalCapable interface {
    OpenPTY(ctx context.Context, req OpenPTYRequest) (TerminalStream, error)
    AttachPTY(ctx context.Context, terminalID string) (TerminalStream, error)
    ResizePTY(ctx context.Context, terminalID string, cols, rows uint16) error
    SignalPTY(ctx context.Context, terminalID string, signal string) error
}
```

首版选择 **Cube + E2B** 两个后端完成硬验收；Local/Docker 保留一次性命令，PTY 适配作为加分项。WebSocket 使用显式帧类型：`open`、`stdin`、`stdout`、`stderr`、`resize`、`signal`、`exit`、`heartbeat`、`error`。每个帧携带 tenant/session/terminal 序号，服务端从认证上下文取租户，绝不信任客户端传入的 tenant ID。

断线后保留短租约和环形输出缓冲，可用最后序号重连；达到空闲或最长运行时间后自动终止。

#### B. 文件操作永远由服务端做路径裁决

统一根目录 `/workspace/output`，所有文件 API 在调用后端前执行：

1. URL decode 后拒绝 NUL、绝对路径和 `..`。
2. `Clean` 并拼接根路径。
3. 对现有路径解析符号链接，对新路径验证最近现有父目录。
4. 确认最终路径仍在租户会话根目录内。
5. 写操作执行配额、文件数、单文件大小和扩展名策略。

上传、下载、重命名、删除均记录操作者、原路径、目标路径、结果和请求 ID。测试覆盖双重编码 traversal、符号链接逃逸、同名前缀目录、跨租户 session ID 猜测。

#### C. 制品清单和三类无下载预览

扩展当前 `MessageArtifact`，增加独立的 `ArtifactManifest`：

```json
{
  "kind": "presentation",
  "mime": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
  "title": "月度分析",
  "entrypoint": "report.pptx",
  "size": 182034,
  "preview": {"renderer": "pptx", "status": "ready"}
}
```

类型识别以 magic bytes/MIME 为主、扩展名为辅：

- PPT/PPTX：利用仓库已有 `@vue-office/pptx` 分页查看，失败时回退服务端生成的只读缩略图。
- XLS/XLSX：利用已有 `xlsx` 库渲染表格，限制工作表、行列数和公式执行；默认显示值而非执行公式。
- HTML：在独立预览源或无认证 Cookie 的一次性 URL 中加载，iframe 使用 `sandbox`，不授予 `allow-same-origin`，CSP 默认 `default-src 'none'`，按需开放内联样式和 data 图片。

HTML 安全验收页面主动读取父页面 DOM、Cookie、localStorage 和鉴权 API；四项都必须失败，并在自动化浏览器测试中断言。

#### D. 资源控制与审计

- 会话级 CPU、内存、磁盘、并发终端、空闲时间、最大执行时间。
- 后端硬限制为第一防线，服务端 watchdog 为第二防线。
- 达限先发 `SIGTERM`，短暂宽限后强制终止，并把原因写入终端退出帧和审计日志。
- 每条命令记录 tenant、user、session、terminal、命令摘要、开始/结束时间、退出码、后端和资源峰值；敏感环境变量需脱敏。

#### E. PPT 生成 Skill 作为端到端证明

提供一个可复用 Skill：读取结构化提纲和数据，生成 `.pptx` 到 `/workspace/output`，同时写入 manifest。最终演示不是单独跑脚本，而是：Agent 调 Skill、终端实时输出、文件树出现制品、右侧立即逐页预览、审计页可还原全过程。

### 4.4 范围控制

| 范围 | 内容 |
|---|---|
| 必须完成 | Cube/E2B 两后端 PTY、终端交互、受控文件操作、PPT/HTML/XLSX 预览、租户/路径/iframe 隔离、资源终止、命令审计 |
| 冲奖加分 | 断线续接、多人只读协作、制品版本对比、缩略图异步队列、Docker PTY |
| 明确不做 | 完整 Web IDE、任意端口公网暴露、浏览器内代码调试器、无限格式预览 |

### 4.5 量化验收指标

| 指标 | 目标及证据 |
|---|---|
| 多后端一致性 | 同一套端到端测试在 Cube/E2B 运行，命令、resize、interrupt、退出状态均通过 |
| 租户隔离 | 两租户并行创建终端和同名文件，跨租户访问用例 100% 拒绝 |
| 路径安全 | traversal、symlink、编码绕过等测试集 100% 拒绝，拒绝发生在服务端 |
| 预览能力 | PPTX、HTML、XLSX 三类均在页面内查看，iframe 四类越权探测全部失败 |
| 资源治理 | CPU、内存、超时至少各触发一次自动终止，退出原因和审计一致 |
| 实时体验 | 内网环境终端输出 P95 首字节延迟建议控制在 300ms 内，并报告真实环境 |

### 4.6 6 分钟演示脚本

1. 左右并排打开 Cube 和 E2B 会话，同一命令实时输出；resize 后 TUI 正常布局。
2. 启动长任务，发送 Ctrl-C，两个后端都返回一致的退出结果。
3. 两租户同时运行，尝试猜测对方 session 和文件路径，服务端拒绝。
4. Agent 调 PPT Skill，文件树出现 PPTX，右侧逐页预览；再切换 XLSX 和 HTML。
5. HTML 恶意页尝试读取父页和认证信息，安全面板显示全部失败。
6. 启动超时/超内存任务，系统自动终止；审计页按时间线展示每条命令。

### 4.7 排期与风险

| 日期 | 里程碑 |
|---|---|
| 8/21～8/24 | 冻结协议、终端状态机、文件/制品 API；前端骨架 |
| 8/25～8/29 | Cube/E2B PTY、WebSocket、resize/interrupt、租户绑定 |
| 8/30～9/3 | 文件管理、路径测试、三类预览；形成中期 Demo |
| 9/4 | 中期材料：双后端终端、至少一种预览、隔离测试结果 |
| 9/5～9/8 | 资源治理、审计、PPT Skill、HTML 安全测试 |
| 9/9～9/10 | E2E、并发/延迟测试、浏览器兼容、备用录屏 |
| 9/11～9/12 | 冻结、打 tag、提交 |

最大风险是远程供应商的 PTY 能力和生命周期不同。应在第一周用探针验证能力，不支持时通过统一 gateway 做适配，但不承诺不可实现的终端语义。第二风险是预览器安全，因此 HTML 必须使用最小权限设计，绝不能为了兼容而加入 `allow-same-origin`。

---

## 五、课题三：EvalOps——可复现评测与成本可观测平台

### 5.1 一句话方案

把当前内存态评测升级为“配置和数据可追溯、结果持久化、CI 能阻断质量回归、模型调用与缓存成本可核算”的 EvalOps 系统，并用两组前后对照实验证明 embedding 缓存和 Wiki Prompt 前缀稳定化的收益。

![课题三总体架构](assets/topic-3-architecture.drawio.png)

### 5.2 为什么这是最稳的获奖课题

当前 WeKnora 已具备评测数据结构、质量指标、模型 token/cache 字段和 Langfuse 包装，说明基础不为零；但评测任务主要是内存存储，调用用量多为日志，模型页面也不能回答“哪个模型在什么时间花了多少钱”。这个课题能通过数据库、CLI、CI、图表和基准实验形成完整证据链，且每项官方要求都可自动化验收。

### 5.3 系统设计

#### A. 可复现评测对象

新增版本化配置 `benchmark.yaml`：

```yaml
version: 1
name: smoke-rag-v1
dataset:
  path: evaldata/smoke.jsonl
  sha256: "..."
knowledgeBase:
  fixtures: evaldata/docs/
  chunking: {size: 512, overlap: 64}
retrieval: {topK: 8, keyword: true, rerank: true}
generation:
  modelRef: eval-chat
  temperature: 0
metrics: [hit_rate, mrr, ndcg, faithfulness, relevance, cost, latency]
thresholds:
  mrr: {min: 0.70, maxRegression: 0.03}
  faithfulness: {min: 0.80, maxRegression: 0.02}
```

一次运行固定并持久化：数据集内容 hash、知识库 fixture hash、完整非密钥配置、模型/提供商/维度、Prompt 版本、解析器版本、随机种子、WeKnora commit SHA、容器镜像和环境信息。模型配置指纹不得包含 API Key。

提供唯一标准入口：

```bash
weknora eval run --config benchmark.yaml --wait --output artifacts/eval
```

CI 和本地都调用同一个 CLI，不维护两套执行逻辑。清洁环境中用 Docker Compose 拉起依赖、导入固定 fixture、运行评测并输出 JSON、JUnit 和 Markdown 摘要。

#### B. 持久化与可恢复状态机

建议新增：

- `evaluation_runs`：配置快照、代码版本、状态、时间、汇总指标。
- `evaluation_cases`：问题、标准答案、切分结果和最终分类。
- `evaluation_stages`：retrieval/rerank/generation/judge 各阶段输入摘要、输出、耗时和用量。
- `evaluation_metric_values`：指标名、版本、数值、置信区间。

后台任务进入现有任务队列体系，不再依赖进程内 goroutine。每个 case 幂等，可从最后成功阶段恢复；取消和失败后保留已完成结果。评测创建的临时知识库使用带租约的资源记录，异常退出后由清理任务回收。

#### C. 四类结果统一呈现

1. 检索质量：Hit Rate、Recall@K、MRR、NDCG、上下文覆盖率。
2. 回答质量：正确性、相关性、忠实度；LLM judge 必须固定 prompt/model，并保存原始判定和版本。
3. 成本：prompt/completion/cache read/cache write token、embedding/rerank 次数、按价格快照核算的金额。
4. 延迟：总耗时及 retrieval/rerank/generation P50/P95。

成本使用“运行时价格快照”，避免模型价格后来变化导致历史报表漂移。提供商不返回 cache 信息时显示 `unsupported/unknown`，不得伪装成 cache miss。

#### D. 回归门禁要避免随机误杀

门禁同时使用绝对下限和相对退化：

- 核心指标低于绝对下限直接失败。
- 相对基线退化超过阈值，且 bootstrap 95% 置信区间支持退化时失败。
- 样本过少或 judge 不稳定时标记 `inconclusive`，要求人工审查，不直接宣称提升。

内置一条“故意退化”验证：将 `topK` 降低或关闭关键检索通道，CI 必须变红；还原后变绿。PR 输出最差 case、指标 delta、成本 delta 和产物链接，使“会阻断回归”可现场证明。

#### E. 模型调用台账

在 chat/embed/rerank/VLM/ASR 的统一 wrapper 层写入 `model_call_ledger`，字段包括：

- tenant、request/run/session、用途、provider/model/config fingerprint。
- token 或输入条目数、cache 状态、耗时、状态码、错误类型。
- 价格版本、估算成本、创建时间。

写台账失败不能阻断主请求，可经有界缓冲异步批量落库；但必须有丢弃计数和告警。模型页面按时间、租户、用途和模型聚合调用量、缓存命中、成本、错误率、P95，而不是仅统计模型被配置引用的次数。

#### F. Embedding 缓存

在 embedding wrapper 链增加缓存层：

```text
key = tenantScope + provider + baseURLFingerprint + model + dimension
      + purpose + normalizationVersion + sha256(normalizedText)
```

- `BatchEmbed` 拆分 hit/miss，仅请求 miss，最后按原顺序合并。
- 使用 singleflight 防止相同文本并发击穿。
- 模型、维度、归一化版本变化自动失效。
- 默认租户隔离，避免通过命中侧信道泄漏跨租户文本；如未来共享，必须显式匿名公共语料域。
- 记录 hit/miss/bytes/latency，不保存明文文本到可观测标签。

基准实验使用同一知识库重复索引两次，报告第二次 embedding 调用数和总耗时；目标是在完全相同语料下调用数下降至少 80%，但以真实结果为准。

#### G. Wiki Prompt 前缀稳定化

固定系统指令、工具定义和稳定知识上下文在前，可变问题、时间、请求 ID 放在后；禁止把随机值插入稳定前缀。复用现有 prefix fingerprint 观测，记录每次前缀 hash、provider cache 状态和命中率。

用固定 Wiki 语料和查询集做 A/B：旧顺序与稳定顺序各多轮运行，报告 cache read token、命中率、首 token 延迟和费用。建议目标为命中率提升 30 个百分点或成本显著下降；样本、模型和运行时间窗必须一致。

### 5.4 范围控制

| 范围 | 内容 |
|---|---|
| 必须完成 | 持久化评测、一键复现、四类结果、CI 回归阻断、调用台账、模型页、Embedding 缓存、Wiki cache 对照 |
| 冲奖加分 | 8 解析器横评、趋势基线、结果 diff UI、预算告警、公共最小评测集 |
| 明确不做 | 首版支持所有外部评测框架、用单一 LLM judge 代替全部客观指标、宣称估算成本等于账单 |

### 5.5 量化验收指标

| 指标 | 目标及证据 |
|---|---|
| 一键复现 | 清洁环境执行一条命令，生成同结构指标与完整运行指纹；确定性指标结果一致 |
| 回归阻断 | 故意降低召回的变更使 CI 失败，报告定位到受影响 case；恢复后通过 |
| 持久化 | 服务重启后运行、case、阶段结果和失败原因完整可查询 |
| 成本可见 | 模型 × 时间窗口图表完全由 DB 台账聚合，可追溯到 run/request |
| Embedding 缓存 | 相同语料二次索引调用数建议下降 ≥80%，同时证明内容或模型改变会 miss |
| Wiki 缓存 | 固定查询集 A/B 报告命中率、cache token、延迟和成本，目标提升 ≥30pp |

### 5.6 6 分钟演示脚本

1. 清洁环境执行一条命令，页面实时出现评测 run 和四类结果。
2. 打开任一 case，沿 retrieval → rerank → generation 查看耗时、成本和质量。
3. 提交故意退化配置，CI 变红并指出 MRR 退化和最差问题。
4. 打开模型页，按模型和时段查看调用、缓存、费用、P95，钻取回该 run。
5. 对同一知识库二次索引，展示 embedding 实际请求数显著下降。
6. 切换 Wiki Prompt 顺序 A/B，展示前缀 hash 稳定和 cache 指标改善。

### 5.7 排期与风险

| 日期 | 里程碑 |
|---|---|
| 8/21～8/24 | 冻结数据模型、配置格式、运行指纹；评测结果落库 |
| 8/25～8/29 | CLI/清洁环境、阶段结果、四类指标、结果页 |
| 8/30～9/3 | CI 门禁、故意退化夹具、调用台账和模型页；中期 Demo |
| 9/4 | 中期材料：可复现 run、数据库结果、首次回归报告 |
| 9/5～9/8 | Embedding 缓存、Wiki Prompt A/B、统计与性能测试 |
| 9/9～9/10 | 补齐文档、价格快照、失败恢复、完整基准结果 |
| 9/11～9/12 | 冻结、tag、提交 |

主要风险是 LLM 输出随机造成 CI 波动。解决办法是把检索客观指标作为强门禁，生成质量采用固定模型/温度、重复样本和置信区间；不确定结果进入人工审查。另一个风险是台账写入影响在线延迟，必须使用批量异步写入并做压测。

---

## 六、课题四：Learning Graph——知识网络与引导学习

### 6.1 一句话方案

将现有长期记忆、文档亲和度和 Wiki 图谱连接起来，把“读过”升级为“有证据的掌握度”，再依据先修关系、知识盲区和兴趣生成可解释的 Next Best Node，引导用户从当前知识走向最值得学习的下一节点。

![课题四总体架构](assets/topic-4-architecture.drawio.png)

### 6.2 差异化判断

当前代码已经具备租户隔离的 memory 表、文档亲和度，以及 Wiki 图节点的 `familiar` 标记。参赛方案不应重复做一个“熟悉/不熟悉”的颜色层，而应完成三个跨越：

1. 从文档熟悉度升级到**节点级、证据化、带置信度的掌握度**。
2. 从静态图谱升级到**可解释的下一步学习决策**。
3. 从好看的可视化升级到**可验证有效、可查看/导出/删除的用户模型**。

### 6.3 核心设计

#### A. MVP 的知识节点选 Wiki 页面

首版以 Wiki page 作为稳定节点，复用现有 slug、链接图和 source refs，避免临时构造一套不稳定概念本体。记忆/行为映射优先级：

1. 记忆中有 `source_ref`：精确映射到 Wiki 来源页面。
2. 命中文档但无页面引用：通过文档与 Wiki 来源关系映射。
3. 仍未映射：使用实体/链接/embedding 候选，只有超过阈值才建立弱映射。
4. 无可靠映射：保留为未归类证据，不让 LLM 强行“猜一个节点”。

每条映射保存方法、分数和版本，以便解释和重新计算。制作一份人工标注映射集，报告 Precision/Recall，而非只展示案例。

#### B. 掌握度不是 LLM 打的一个分

为每个用户节点维护 Beta 后验：

```text
alpha = 1 + Σ(positive_evidence_weight × time_decay)
beta  = 1 + Σ(negative_evidence_weight × time_decay)
mastery = alpha / (alpha + beta)
confidence = 1 - exp(-(alpha + beta - 2) / k)
```

证据分级建议：

| 证据 | 方向与权重原则 | 说明 |
|---|---|---|
| 浏览/点击 | 极弱正证据，上限封顶 | 只能表示接触过，不能证明掌握 |
| 多次检索并引用 | 弱正证据 | 说明能找到和使用，但可能依赖系统 |
| 选择题/结构化题正确 | 强正证据 | 使用确定答案或结构化评分 |
| 错题或主动表示不理解 | 强负证据 | 快速暴露盲区 |
| 费曼式解释覆盖关键概念 | 中强正证据 | LLM 可提取要点，但分数由版本化 rubric 计算并保留明细 |
| 长期未使用 | 时间衰减 | 降低证据有效性，不直接断言遗忘 |

状态展示同时看均值和置信度：低置信度显示“未知”，有证据但不充分显示“学习中”，只有掌握度和置信度同时超过阈值才显示“已掌握”。LLM 可以生成问题或提取证据，但不能直接输出最终掌握分。

#### C. Next Best Node 推荐

候选先通过先修条件和权限过滤，再计算：

```text
score = prerequisite_readiness
      × (1 - mastery)
      × graph_importance
      × interest_affinity
      × difficulty_fit
      × novelty
```

最后用 MMR 避免推荐集中在同一分支。每个推荐给出人能理解的理由：

> 推荐“向量索引”：你已掌握其两个先修节点；它连接当前三个未掌握主题；最近的检索记录显示你正在处理相关问题。

用户可以选择“已掌握”“稍后”“不感兴趣”或“开始 3 分钟检查”，反馈进入证据层，但“已掌握”只作为自报弱证据，不直接变绿。

#### D. 引导学习闭环

一次最小学习会话包含：

1. 展示为何推荐此节点。
2. 给出短材料或定位到 Wiki 内容，而非重新生成一篇不可追溯文章。
3. 进行 1～3 个结构化检查题或要点复述。
4. 更新掌握度、置信度和证据时间线。
5. 图谱颜色和下一推荐实时变化。

视觉上建议使用灰色=未知、蓝色=学习中、绿色=高置信掌握、红色描边=关键盲区；颜色之外增加图例、形状或纹理，照顾色觉差异。点击节点可展开“为什么是这个分数”，显示证据、衰减和映射来源。

#### E. 用户控制和隐私

所有新表必须含 `tenant_id + subject_id`，服务层从认证上下文注入，不允许客户端指定任意用户。建议新增：

- `learning_node_states`：alpha/beta、状态、算法版本、更新时间。
- `learning_evidence`：来源、方向、权重、时间、映射方法、可撤销标识。
- `learning_recommendations`：候选分数、解释、用户反馈。

提供“我的学习画像”页：查看全部节点和证据、导出 JSON、删除单条证据、重算掌握度、清空学习画像。删除后应级联或生成 tombstone，确保异步任务不会把旧证据重新写回。自动化测试覆盖跨租户读取、导出和删除后的重建行为。

### 6.4 效果验证设计

不能只让用户说“图很好看”。建议分三层验证：

#### 离线正确性

- 人工标注 100～200 条“记忆/来源 → Wiki 节点”映射，报告 Precision、Recall 和拒识率。
- 构造先修图 fixture，验证未满足先修的节点不会被推荐。
- 用固定证据序列验证掌握度单调性、衰减、删除后重算和版本迁移。

#### 掌握度校准

用保留题集检验预测掌握度与实际正确率，报告 Brier Score、ECE 和分桶曲线。对照组是“仅由 LLM 阅读对话后主观打分”或“只按阅读次数”，目标是证明证据模型更稳定、更可解释，而不是只比较平均分。

#### 小规模用户实验

在时间允许时招募 8～12 名体验者，采用交叉设计：A 为普通 Wiki/图谱，B 为引导学习。完成同一组检索与理解任务，比较：

- 正确完成率和完成时间。
- 第一次尝试正确率、保留题得分。
- 推荐接受率、解释有用度。
- 用户是否能准确说出系统为何判断其掌握/不掌握。

样本较小时只报告效应量和置信区间，不宣称普遍显著。

### 6.5 范围控制

| 范围 | 内容 |
|---|---|
| 必须完成 | Wiki page 节点、证据映射、掌握度+置信度、引导推荐、图谱交互、证据解释、租户隔离、查看/导出/删除、离线评测 |
| 冲奖加分 | 结构化检查题、校准实验、小规模用户研究、学习路径回放、多臂 bandit 探索 |
| 明确不做 | 首版自动构建完整概念本体、用 LLM 单分数当真值、宣称系统能诊断教育能力、无依据的强制学习顺序 |

### 6.6 量化验收指标

| 指标 | 目标及证据 |
|---|---|
| 节点映射 | 人工标注集 Precision 建议 ≥90%，同时报告 Recall 和拒识率 |
| 可解释掌握度 | 每个非未知状态都能回溯到证据；删除证据后结果可确定重算 |
| 推荐约束 | 先修、权限、已删除/屏蔽节点的违反数为 0 |
| 校准能力 | 报告 Brier/ECE，并相对阅读次数或 LLM 主观基线改善 |
| 用户价值 | 体验实验报告任务完成、耗时、推荐接受率；建议推荐接受率目标 ≥60% |
| 隐私 | 跨租户、导出范围、删除及异步重建测试 100% 通过 |

### 6.7 6 分钟演示脚本

1. 新用户打开图谱，节点均为未知；导入一段带来源的真实交互历史。
2. 图谱出现少量“学习中”节点，点击查看每一条证据和映射置信度。
3. 系统推荐下一节点并解释先修、盲区和兴趣原因。
4. 用户完成一个短学习与检查题，掌握度、置信度、图颜色和下一推荐同时变化。
5. 展示自报“已掌握”不会直接变绿，错题会影响后验，证明不是迎合用户。
6. 导出画像、删除证据并重算；切换另一租户验证完全隔离。

### 6.8 排期与风险

| 日期 | 里程碑 |
|---|---|
| 8/21～8/24 | 冻结节点定义、证据模型、映射优先级、数据库设计 |
| 8/25～8/29 | source_ref 映射、掌握度服务、证据时间线、图谱 overlay |
| 8/30～9/3 | Next Best Node、解释、最小引导会话；形成中期 Demo |
| 9/4 | 中期材料：运行原型、掌握度公式、首批映射/推荐测试 |
| 9/5～9/8 | 校准数据、离线评测、查看/导出/删除、租户测试 |
| 9/9～9/10 | 小规模体验、结果分析、交互打磨、备用录屏 |
| 9/11～9/12 | 冻结、tag、提交 |

最大风险是“掌握度”缺少真值。因此一开始就把它定义成有不确定性的预测，并用保留题校准，不把阅读次数或 LLM 判断当事实。第二风险是节点映射质量，宁可拒识也不强配；首版固定 Wiki page 粒度，概念级图谱留作加分项。

---

## 七、四课题验收证据矩阵

| 课题 | 官方硬要求的关键闭环 | 最有说服力的自动化证据 | 现场“记忆点” |
|---|---|---|---|
| 1 | 外部仓插件、零改主仓、权限强制、增量同步、开发文档 | 清洁主仓安装测试、恶意插件安全测试、单文件增量计数、第三方契约测试 | 插件主动联网但被真正阻断 |
| 2 | 两后端终端、租户隔离、越界拒绝、三类预览、资源终止、命令审计 | 后端契约 E2E、路径攻击集、恶意 iframe 浏览器测试、资源压力夹具 | Agent 生成 PPT 后无需下载立即预览 |
| 3 | 一键复现、回归阻断、DB 仪表盘、Embedding/Wiki 缓存改善 | 清洁环境 CLI、故意退化 PR、SQL 对账、A/B 原始结果 | 改坏召回后 CI 当场变红并定位案例 |
| 4 | 节点/掌握度/数据/评测、可运行原型、效果验证、隔离及用户控制 | 标注映射集、校准曲线、推荐约束测试、导出删除 E2E | 一次检查题让图谱和下一推荐可解释地变化 |

## 八、答辩叙事模板

建议四案都使用同一条 7 页答辩结构：

1. **问题**：当前代码或体验的具体缺口，不泛讲行业趋势。
2. **洞察**：为什么表面功能不足以解决问题，例如 manifest 不等于权限、图谱颜色不等于掌握。
3. **方案**：一张架构图，只讲主数据流和信任边界。
4. **关键难点**：选择最硬的两个问题深讲，展示取舍。
5. **证据**：官方验收矩阵和失败路径演示。
6. **结果**：真实量化数据、对照组、环境和限制。
7. **开源价值**：哪些模块、模板、数据和文档可以被社区继续使用。

评委追问时，优先回答“如何证明”，再回答“未来还能做什么”。未完成项要诚实标为 roadmap，避免把界面 mock 当成实现。

## 九、最终提交倒排

官方流程中，最终截止为 **2026-09-13 00:00（北京时间）**，等价于 9 月 12 日结束时，建议至少提前半天提交。中期节点为 9 月 4 日。

| 时间 | 必须完成 |
|---|---|
| 9/3 晚 | 中期 Demo 可运行；整理选题/产出、已完成、当前结果、阻塞和后续计划 |
| 9/4 | 提交中期材料，并冻结最后一周范围 |
| 9/8 | 功能冻结，所有官方硬验收项有对应测试 |
| 9/9～9/10 | 性能/安全/效果实验复跑；校对 README 和验收矩阵 |
| 9/10 晚 | 代码冻结，备用录屏、截图和原始结果齐全 |
| 9/11 | 在最终 commit 上打 tag，核对 tag 指向和完整 commit SHA |
| 9/12 上午 | 生成并检查 `submission.yaml`，按要求发送最终邮件 |

最终材料至少包含：

- 可访问的代码仓 URL。
- 最终 tag 名和完整 commit SHA，二者必须指向同一提交。
- 从清洁环境启动的 README、测试和演示命令。
- `submission.yaml`。
- `docs/acceptance-matrix.md`、架构图、基准原始结果和演示 runbook。
- 若群通知与文档冲突，以最新群通知为准。

## 十、立项前的最后决策

若目标是“在有限周期内最大化获奖概率”，建议不要四题同时开发。先在 24 小时内为候选课题做一个最小技术探针：

- 课题 1：外部 gRPC 插件 + Docker 断网能否在 CI 稳定运行。
- 课题 2：Cube/E2B 是否都能提供所需的 PTY、resize 和 signal 语义。
- 课题 3：一条评测 case 能否完整落库，并从 wrapper 获得可靠用量字段。
- 课题 4：现有 memory source refs 到 Wiki page 的真实映射覆盖率有多高。

探针结果用于选题，不计入最终产品范围。若没有明显团队偏好，建议主攻 **EvalOps**，第二选择 **Learning Graph**；它们分别提供最强的工程确定性和最好的创新叙事。

---

## 附：代码基线锚点

方案落地时优先从下列现有模块扩展，避免平行造轮子：

- 插件框架：`internal/datasource/connector.go`、`internal/container/container.go`、`internal/infrastructure/docparser/engine_registry.go`、`internal/infrastructure/web_search/registry.go`。
- 沙箱工作台：`internal/sandbox/sandbox.go`、`internal/sandbox/remote_client.go`、`internal/sandbox/session_manager.go`、`internal/application/service/artifact_collector.go`。
- 评测与成本：`internal/types/evaluation.go`、`internal/application/service/evaluation.go`、`internal/types/chat.go`、`internal/models/chat/usage.go`、`internal/models/embedding/embedder.go`。
- 学习网络：`migrations/versioned/000084_memory.up.sql`、`internal/application/service/chat_pipeline/memory_affinity.go` 及 Wiki graph 的 familiar 标记链路。

本方案使用当前仓库基线进行适配分析；正式开发前应在最终选题分支重新核对接口和迁移版本。
