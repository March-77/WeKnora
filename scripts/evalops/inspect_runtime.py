"""Read-only isolated DB inspection; never prints connection or model secrets."""
import argparse
import hashlib
import json
from pathlib import Path

import psycopg

from cloud_service import RUNTIME, local_env
from datasets import canonical


def inspect(output):
    secret = local_env()
    with psycopg.connect(host="127.0.0.1", port=55442, dbname="evalops_cloud", user="evalops",
                         password=secret["POSTGRES_PASSWORD"], options="-c default_transaction_read_only=on") as db:
        def rows(sql):
            with db.cursor() as c:
                c.execute(sql)
                return c.fetchall()
        result = {"operation": "read_only_runtime_audit", "provider_requests": 0,
                  "db_version": rows("SELECT version()"),
                  "run_status_counts": rows("SELECT status,count(*) FROM evaluation_runs GROUP BY status"),
                  "in_flight": rows("SELECT count(*) FROM evaluation_runs WHERE status NOT IN ('succeeded','failed','cancelled')")[0][0],
                  "cases": rows("SELECT count(*) FROM evaluation_cases")[0][0],
                  "ledger_rows": rows("SELECT count(*) FROM model_call_ledgers")[0][0],
                  "active_kb": rows("SELECT count(*) FROM knowledge_bases WHERE deleted_at IS NULL")[0][0],
                  "models": rows("SELECT id,name,source,parameters->>'provider',parameters->>'base_url',parameters->'embedding_parameters'->>'dimension' FROM models WHERE deleted_at IS NULL"),
                  "binary_sha256": hashlib.sha256((RUNTIME / "weknora-server.exe").read_bytes()).hexdigest()}
    with output.open("xb") as out:
        out.write(canonical(result))
    print(json.dumps(result))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--output", type=Path, required=True)
    inspect(p.parse_args().output)
