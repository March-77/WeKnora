# 课题三云端 pilot 验证记录（2026-09-06）

结论：真实云端链路已通过有限修复补测；首轮 pilot 检索实现有缺陷且日志证据不完整，保留为失败的链路检查。不存在正式质量基线。实际数量、全部费用和证据见 [真实结果报告](real-results-2026-09-06-cloud-pilot.md)。

## 起点与部署

从本地 `codex/rhino-evalops-validation` 最新提交 `9f2fba2c45afe4ff6e1037a2764e858be615898b` 创建 `codex/rhino-evalops-cloud-pilot`，新 worktree 为 `C:/Users/Zherui/Desktop/WeKnora-evalops-cloud-pilot`。该提交及此前未推送实现均在祖先链。原工作区/验证工作区 clean，原分支/main 未变。没有 fetch、推送、Tag、远程 CI 或发送材料。

准备实现提交 `cc82a66bb8381a240898a849e5ebc276015e9461`；首次 10 个 run 使用此源码。查询修复提交 `a236f9c90e7a996f4963088251fd511f83202837`；两项补测使用此源码。Windows 原生服务编译通过；修复可执行文件编译时源码已包含查询修复，Git 提交前构建的 VCS dirty 元数据不作为不可变构建证明，另存二进制 SHA256 与源码提交。

隔离部署为 `deploy/evalops-cloud.compose.yaml` 的 PostgreSQL/Redis 加本机应用；Docker 项目 weknora-evalops-cloud-pilot，数据库 55442、Redis 56383、服务 http://127.0.0.1:18086，均 loopback。模型推理仅经两个指定官方云端 API。没有本地模型、权重下载或 fake provider 正式评测。

全部首轮 run 已终态后才停止旧服务并换入修复二进制，数据库/Redis 卷保留。这是空闲维护换版，不是“真实在途恢复验证”，不据此宣称 graceful shutdown、旧 worker 拒写或 exactly-once 已在云端验证。当前修复服务健康检查 200，留待后续使用；没有自动扩大或定时计费任务。

## 实际修复与必要验证

1. DeepSeek 官方原生 thinking 参数、SDK 零值 temperature、max_tokens 传递；显式非思考仍返回 reasoning 时拒绝。HTTP 原始响应保留实际 model/fingerprint/id 与 usage 是否存在，缺失用量不当作报告的 0。错误中 key 脱敏。
2. SiliconFlow Embedding 实际维度/数量/响应索引检查；按真实子批次记录 provider_requests 和 prompt_tokens，去掉 EvalScope 的隐式传输重试及空响应三次重放。缺失用量保持 unknown。
3. 免费云端 Embedding 仅在完整、确定、同币种零价格快照下预留零费用，仍计调用、保存账本、要求 allowPaid、保留 remote/provider；不能用 local 来源绕过预算。
4. SQLite 跨 run campaign 提交前分配整笔上限，绑定授权指纹、阶段和输出身份，拒绝重复提交及越界，不在失败/恢复后清零。仅 probe/pilot 在本轮授权执行范围。
5. 独立模型 YAML 用变量引用；应用/租户/模型注册脚本仅从本机凭据文件读取，并输出状态而非 key。服务配置与 WeKnora 租户 key 独立。
6. pilot/stage2 配置、10 条目完整性、smoke-only 不晋升基线、全分页 ledger 导出；增加终态之外的真实链路审阅，空查询或缺少生成请求会停止后续条目。
7. 源异常在固定抽样后校验；未选异常完整记录，选中则拒绝，不改哈希、题目、证据、正式指标阈值。
8. 真实 pilot 暴露的 RewriteQuery 未初始化已修复，离线测试覆盖纯检索/生成两条 session 边界；只补测 CMRC/DuRetrieval 各 2 条。另修复日志格式并增加完整原始案例分页保存。

| 验证 | 结果 / 证据 |
|---|---|
| 准备阶段离线专项 | tests-3：adapters/backend/client/cli 均 0；后端顶层 2884 pass / 8 skip |
| 最终修复后专项 | tests-query-fix-final：adapters/backend 均 0；后端顶层 2885 pass / 8 skip |
| 最终烟测脚本回归 | tests-smoke-review：18 Python tests 通过 |
| 服务/CLI 编译 | server-build-2、server-queryfix-build、cli-build exit 0 |
| 真实接口 | 2 次请求；保留标点断言失败与独立链路审阅，无计费重试 |
| 首轮 | 40/40 执行并持久化；人工链路审阅失败，不能当作基线 |
| 必要补测 | 4/4 执行并持久化；两条路径查询、召回、生成/无生成与账本通过 |
| 正式门禁 | 12 个 run 全部 inconclusive，配对数 24 未降低 |
| 清理 | 12 个释放标记；active KB/文档/分块=0，向量行=0；软删除历史仍在 |

保留失败记录：早期编译 typo、Windows SQLite 未关闭连接及测试 PATH 误用旧 Python 已修复；查询回归首次测试夹具遗漏 Conversation 导致 panic，补全后通过；一次全组测试遇到已有 `TestMCPToolApprovalConcurrentColumnPatches` SQLite table locked，最终全组重跑通过；一次旧 GOROOT=Go1.16 与 Go1.26 不匹配，更正为隔离工具链后通过。失败输出没有删除。前端未修改，本轮不重复跑前端，沿用前轮记录但不宣称本轮新验证。未选真实 API/Memory 测试和 Windows 不支持项仍为 skip。

## 费用上限与后续阶段

所有下表金额为 CNY **执行保护上限提案**，包括该阶段建库、重建及必要失败/重试，不是完成保证或用户已同意所有实验。计费请求必须先从同一个 campaign 分配整笔 run/实验上限。当前仅 probe/pilot/必要修复已启用。即使用户不设总上限，也不自动执行所有阶段。未知价拒绝，指定免费价变化后须重新核实。

主阶段按输入约 2k–12k token、输出最多 256、全按峰时未命中估计：pilot ¥0.30–1.38，stage2 ¥1.20–5.53，quick ¥4.78–22.06。建库/重建的指定 SF 模型当前免费，但请求与 token 单独计数；费用非零时须重做提案。预算以每次生成 ¥0.21 预留覆盖 65,536 输入字节加 2,048 协议 token 和 512 输出 token；超输入限制会失败，不截掉必需证据。

| 阶段 | 实际/拟执行规模 | 阶段保护上限 | 按表顺序累计 | 本轮状态 |
|---|---|---:|---:|---|
| 接口验证 | 1 chat + 1 embedding | 1 | 1 | 已执行 |
| pilot | 40 条一次；必要补测 4 条 | 12 | 13 | 已执行，未晋升基线 |
| 第二阶段 | 80 原始/160 展开，最多144生成 | 40 | 53 | 已准备，未执行 |
| 原 quick | 320 原始/640 展开，最多576生成 | 150 | 203 | 已准备，未执行 |
| quick 配对回归 | 候选人工审阅后，同配置 640 条 | 150 | 353 | 待审阅/授权阶段 |
| 受控退化 | 独立 640 条上限，不改阈值/造分 | 150 | 503 | 待前置回归通过 |
| 在途恢复 | 独立 run，不清零预算，有限重试 | 150 | 653 | 未验证 |
| Rerank 对比 | 独立派生配置 640 条，指定免费 Rerank | 150 | 803 | 未验证 |
| full | 锁定源共13,924原始/16,924展开，14,624生成 | 3500（草案） | 4303 | 源异常阻塞；未执行 |
| Embedding 缓存 | quick pooled 条目三臂，含3次独立重建 | 450（草案） | 4753 | 未执行 |
| Wiki 缓存 | 先最多100生成请求的独立比较 | 25（草案） | 4778 | 未执行，提示词范围待审阅 |

上表后五项是独立实验草案，尚未写入有效授权。full 草案按 14,624 次生成 × ¥0.21 × 1.1（有限修复余量）≈¥3,378.15，取 ¥3,500；原 full 的数据/指标/512 输出不改变，但执行预算需显式采用64KiB输入保护。如果最终提示词超过该保护，必须停止重新估价，不能截掉证据或用预算草案声称整套可完成。按2k–12k输入/512输出估计 full 生成约¥155–594，仍不是账单或保证。全部 locked 源已经在115MiB范围内取得，full 当前锁本身不需另下载文件；Wiki 新材料尚未列入下载范围。

Embedding/Wiki 旧实验入口还需接入跨 run campaign 分配并审阅其派生配置/分页和缓存参数后才可用于付费执行；本轮未调用它们，不能把准备脚本的存在当作预算覆盖已验证。恢复必须保留同一 run ID/检查点/预算、验证旧 owner 拒写与实际资源清理；checkpoint 提交前窗口可产生额外供应商请求，禁止 exactly-once 承诺。

后续顺序保持160→640，不因本次补测通过自动扩大。quick 首次缺少基线应保留 inconclusive，候选人工审阅后再进行配对、退化、恢复、Rerank；full 源标注异常、DuRetrieval 独立许可依据与缓存实验预算接入仍是明确待办。报告模板及 submission.yaml 未填写模拟或未经核实信息。
