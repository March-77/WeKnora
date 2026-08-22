# Sandbox Studio 性能基准

`cmd/sandbox-studio-bench` 通过真实 REST ticket 和真实 WebSocket PTY，对每条唯一 `printf` 记录从发送 stdin 到 marker 首次出现在 stdout 的延迟，输出所有原始样本及 P50/P95/max JSON。工具不采集凭据。

`--base-url` 可以包含 LocalHub/反向代理公开子路径；工具会把服务端返回的应用根 WS 路径安全地解析到该子路径。`go test ./cmd/sandbox-studio-bench` 使用本地协议服务器验证取票、鉴权头、WS 打开、采样、终止与报告关系，但该测试不生成或冒充真实 provider 性能数据。

```bash
go build -o /tmp/sandbox-studio-bench ./cmd/sandbox-studio-bench

WEKNORA_BENCH_AUTHORIZATION='Bearer <token>' /tmp/sandbox-studio-bench \
  --base-url https://weknora.example \
  --session-id <owned-session> \
  --sandbox-config-id <cube-config> \
  --samples 50 \
  --output docs/rhino-2026/evidence/cube-latency.json
```

也可用 `WEKNORA_BENCH_API_KEY`；多租户 API key 场景加 `--tenant-id`。切换为 E2B config 后重复，期间不改变网络位置、sample 数、模板资源或 WeKnora 副本数。建议预热一次不计入结果，然后各采样至少 30 次。

报告必须同时保留：UTC 时间、版本/commit、region、client→WeKnora 网络位置、provider/template、CPU/memory/disk 硬限制、sample 数、所有 raw latency、P50/P95/max。若发生 reconnect、replay truncation、provider throttling 或错误，应让该轮失败并单独记录原因，不能删除异常样本后重算。

当前仓库未配置真实 Cube/E2B 凭据，因此没有提交伪造的性能数字。证据命名与评审说明见 [`evidence/README.md`](./evidence/README.md)。
