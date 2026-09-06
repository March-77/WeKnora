"""Cloud readiness without inference, weight downloads or credential disclosure.

Only --check-accounts performs requests: GET /models at the two fixed official
endpoints. Provider credentials are read solely from the designated local file.
No response bodies, headers, secrets, or arbitrary exception text are printed.
"""
import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import time
import urllib.error
import urllib.request

from datasets import canonical, digest
from suite import ROOT

KEY_FILE = Path(r"C:\Users\Zherui\.config\weknora\evalops.env")
PROVIDERS = {
    "deepseek": ("DEEPSEEK_API_KEY", "https://api.deepseek.com/models", ["deepseek-v4-flash"]),
    "siliconflow": ("SILICONFLOW_API_KEY", "https://api.siliconflow.cn/v1/models", ["BAAI/bge-m3", "BAAI/bge-reranker-v2-m3"]),
}


def credentials(path=KEY_FILE):
    """Read only the allowlisted names; never fall back to inherited secrets."""
    keys = {}
    if not path.is_file():
        return keys
    for line in path.read_text(encoding="utf-8-sig").splitlines():
        match = re.match(r"^\s*(?:export\s+)?(DEEPSEEK_API_KEY|SILICONFLOW_API_KEY)\s*=\s*(.*?)\s*$", line)
        if match:
            name, value = match.groups()
            if name in keys:
                raise ValueError("duplicate provider credential variable")
            keys[name] = value.strip("\"'")
    return keys


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        # Never forward Authorization to a redirected host.
        return None


def account_status(key, url, models):
    started = time.monotonic()
    request = urllib.request.Request(url, headers={"Authorization": "Bearer " + key})
    result = {"auth": "unverified", "available": {name: None for name in models}}
    try:
        with urllib.request.build_opener(NoRedirect).open(request, timeout=30) as response:
            body = json.load(response)
        ids = {item.get("id") for item in body["data"]}
        result.update(auth="succeeded", available={name: name in ids for name in models})
    except urllib.error.HTTPError as error:
        result.update(auth="failed", http_status=error.code)
    except Exception as error:
        result.update(auth="unverified", error_type=type(error).__name__)
    result["latency_ms"] = round((time.monotonic()-started)*1000)
    return result


def inspect(check_accounts=False):
    keys = credentials()
    providers = {}
    for name, (variable, url, models) in PROVIDERS.items():
        providers[name] = {"credential_present": bool(keys.get(variable)), "auth": "not_attempted", "available": {m: None for m in models}}
        if check_accounts and keys.get(variable):
            providers[name].update(account_status(keys[variable], url, models))
    lock_path = ROOT / "benchmarks/public/sources.lock.json"
    lock = json.loads(lock_path.read_text(encoding="utf-8"))
    return {"observed_at": datetime.now(timezone.utc).isoformat(), "credentials_file_exists": KEY_FILE.is_file(),
            "providers": providers, "inference_requests": 0, "paid_authorization": False,
            "original_questions_evaluated": 0, "evaluation_cases_executed": 0,
            "source_lock_sha256": digest(lock_path.read_bytes()),
            "download_plan": [{"dataset": d["id"], "files": d["files"], "bytes": sum(f["size"] for f in d["files"])} for d in lock["datasets"]],
            "download_bytes": sum(f["size"] for d in lock["datasets"] for f in d["files"]),
            "restriction": "Model listing is not inference verification; response models, dimensions, usage and non-thinking behavior require an authorized probe."}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--check-accounts", action="store_true")
    p.add_argument("--output", type=Path, required=True)
    args = p.parse_args()
    if args.output.exists():
        p.error("use a new output path to preserve evidence")
    try:
        report = inspect(args.check_accounts)
    except Exception as error:
        print(json.dumps({"status": "failed", "error_type": type(error).__name__}))
        return 2
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_bytes(canonical(report))
    print(json.dumps({"providers": report["providers"], "inference_requests": 0, "download_bytes": report["download_bytes"]}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
