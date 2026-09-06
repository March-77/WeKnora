"""Register the isolated evaluation tenant and fixed price snapshots via local APIs.

No inference calls. Writes the WeKnora tenant token only in the private runtime
directory; this token is different from either provider credential.
"""
import json
from pathlib import Path
import urllib.error
import urllib.request

from cloud_service import RUNTIME
from datasets import canonical

HOST = "http://127.0.0.1:18086"


def request(path, payload=None, token=None):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(HOST + "/api/v1/" + path, canonical(payload) if payload is not None else None, headers)
    with urllib.request.urlopen(req, timeout=30) as response:
        return json.load(response)


def main():
    receipt_path = RUNTIME / "bootstrap.json"
    if receipt_path.exists():
        raise ValueError("bootstrap receipt exists; inspect existing tenant before changes")
    account = json.loads((RUNTIME / "admin.json").read_text(encoding="utf-8"))
    # Persist registration receipt before the next mutation; do not repeat a
    # registration if a later request fails.
    registration_path = RUNTIME / "registration.json"
    if not registration_path.exists():
        body = request("auth/register", account)
        user = body["user"]
        registration_path.write_bytes(canonical({"user_id": user["id"], "tenant_id": user["tenant_id"]}))
    registration = json.loads(registration_path.read_text(encoding="utf-8"))
    login = request("auth/login", {"email": account["email"], "password": account["password"]})
    token = login["token"]
    tenant = registration["tenant_id"]
    client_env = RUNTIME / "client.env"
    if not client_env.exists():
        key = request(f"tenants/{tenant}/api-keys", {"name": "cloud-pilot-evaluation", "full_access": True}, token)["data"]["token"]
        with client_env.open("x", encoding="utf-8", newline="\n") as out:
            out.write("WEKNORA_HOST=" + HOST + "\nWEKNORA_API_KEY=" + key + "\n")
    snapshots = [
        {"model_id": "evalops-deepseek-v4-flash", "rates": [
            {"meter": "request", "unit_nanos": 0, "per_units": 1},
            {"meter": "input_uncached_token", "unit_nanos": 3000000000, "per_units": 1000000},
            {"meter": "output_token", "unit_nanos": 9000000000, "per_units": 1000000},
            {"meter": "cache_read_token", "unit_nanos": 100000000, "per_units": 1000000}]},
        {"model_id": "evalops-bge-m3", "rates": [
            {"meter": "request", "unit_nanos": 0, "per_units": 1},
            {"meter": "embedding_input_token", "unit_nanos": 0, "per_units": 1000000}]},
        {"model_id": "evalops-bge-reranker-v2-m3", "rates": [
            {"meter": "request", "unit_nanos": 0, "per_units": 1},
            {"meter": "rerank_item", "unit_nanos": 0, "per_units": 1}]},
    ]
    for price in snapshots:
        price.update(version="official-20260906-peak-ceiling-v1", currency="CNY", effective_from="2026-09-06T00:00:00Z")
        marker = RUNTIME / (price["model_id"] + ".price.json")
        if not marker.exists():
            result = request("evaluation/model-prices", price, token)
            marker.write_bytes(canonical(result))
    report = {**registration, "tenant_key_configured": True, "provider_keys_reused_as_tenant_key": False,
              "price_models": [p["model_id"] for p in snapshots], "inference_requests": 0,
              "price_status": "official peak tariff estimates; not actual supplier bill"}
    receipt_path.write_bytes(canonical(report))
    print(json.dumps(report))


if __name__ == "__main__":
    try:
        main()
    except urllib.error.HTTPError as error:
        print(json.dumps({"status": "failed", "http_status": error.code}))
        raise SystemExit(2)
    except Exception as error:
        print(json.dumps({"status": "failed", "error_type": type(error).__name__}))
        raise SystemExit(2)
