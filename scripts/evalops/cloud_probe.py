"""Two real official API requests, no retry, under a durable campaign allocation."""
import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import time
import urllib.error
import urllib.request

from campaign import allocate
from cloud_preflight import NoRedirect, credentials
from datasets import canonical, digest


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--campaign", type=Path, required=True)
    p.add_argument("--output", type=Path, required=True)
    args = p.parse_args()
    if args.output.exists():
        p.error("use a new output; never overwrite a probe receipt")
    keys = credentials()
    if not all(keys.get(k) for k in ["DEEPSEEK_API_KEY", "SILICONFLOW_API_KEY"]):
        p.error("missing local provider credentials")
    auth = json.loads(args.campaign.read_text(encoding="utf-8"))
    allocation = allocate(args.campaign.parent / auth["state_file"], auth, "probe", str(args.output.resolve()), 1000000000, "CNY")
    args.output.mkdir(parents=True)
    (args.output / "allocation.json").write_bytes(canonical(allocation))
    planned = [
        ("embedding", "https://api.siliconflow.cn/v1/embeddings", "SILICONFLOW_API_KEY",
         {"model": "BAAI/bge-m3", "input": ["WeKnora 云端接口验证。Evidence for retrieval."], "encoding_format": "float"}),
        ("generation", "https://api.deepseek.com/chat/completions", "DEEPSEEK_API_KEY",
         {"model": "deepseek-v4-flash", "messages": [{"role": "user", "content": "Reply with exactly OK."}], "thinking": {"type": "disabled"}, "temperature": 0, "max_tokens": 32, "stream": False}),
    ]
    rows = []
    for name, url, variable, payload in planned:
        row = {"operation": name, "requested_model": payload["model"], "url": url,
               "date": datetime.now(timezone.utc).isoformat(), "provider_requests": 1, "retries": 0,
               "status": "dispatched", "actual_provider_bill": None}
        (args.output / f"{name}.request.json").write_bytes(canonical(payload))
        (args.output / f"{name}.receipt.json").write_bytes(canonical(row))
        started = time.monotonic()
        try:
            request = urllib.request.Request(url, canonical(payload), headers={"Authorization": "Bearer " + keys[variable], "Content-Type": "application/json"})
            with urllib.request.build_opener(NoRedirect).open(request, timeout=90) as response:
                raw = response.read()
                row["http_status"] = response.status
                row["response_headers"] = {k: response.headers[k] for k in ["date", "x-request-id", "x-siliconcloud-trace-id"] if k in response.headers}
            # Belt-and-braces redaction before any upstream data is persisted.
            text = raw.decode("utf-8")
            for secret in keys.values():
                if secret:
                    text = text.replace(secret, "[REDACTED]")
            (args.output / f"{name}.response.json").write_text(text, encoding="utf-8")
            body = json.loads(text)
            row.update(response_model=body.get("model"), response_id=body.get("id"), system_fingerprint=body.get("system_fingerprint"), usage=body.get("usage"))
            if name == "embedding":
                dimensions = [len(v["embedding"]) for v in body.get("data", [])]
                row.update(dimensions=dimensions, status="passed" if dimensions == [1024] else "failed")
            else:
                choice = body["choices"][0]
                reasoning = choice["message"].get("reasoning_content")
                content = choice["message"].get("content", "")
                row.update(reasoning_present=bool(reasoning), finish_reason=choice.get("finish_reason"),
                           status="passed" if not reasoning and "<think>" not in content and bool(content.strip()) else "failed")
                usage = body.get("usage")
                if usage and all(k in usage for k in ["prompt_tokens", "completion_tokens"]):
                    row["estimated_cost_cny_peak_all_miss"] = (usage["prompt_tokens"]*3 + usage["completion_tokens"]*9)/1000000
        except urllib.error.HTTPError as error:
            row.update(status="failed", http_status=error.code, error_type="HTTPError")
        except Exception as error:
            row.update(status="failed", error_type=type(error).__name__)
        row["latency_ms"] = round((time.monotonic()-started)*1000)
        (args.output / f"{name}.receipt.json").write_bytes(canonical(row))
        rows.append(row)
        if row["status"] != "passed":
            break
    report = {"status": "passed" if len(rows) == 2 and all(r["status"] == "passed" for r in rows) else "failed", "results": rows, "evaluation_cases": 0,
              "scope": "Interface probe only; no quality baseline or WeKnora RAG run", "bill_status": "unavailable", "weight_lock": "unavailable: mutable cloud aliases"}
    (args.output / "probe.json").write_bytes(canonical(report))
    files = {p.name: digest(p.read_bytes()) for p in args.output.iterdir() if p.is_file()}
    (args.output / "manifest.json").write_bytes(canonical(files))
    print(json.dumps(report, ensure_ascii=False))
    return 0 if report["status"] == "passed" else 2


if __name__ == "__main__":
    raise SystemExit(main())
