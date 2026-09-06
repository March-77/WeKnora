"""Local isolated service launcher. Provider keys enter only the service env.

Run infrastructure separately with deploy/evalops-cloud.compose.yaml. This file
does not start model inference, change an existing workspace or print secrets.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys

from cloud_preflight import credentials
from suite import ROOT

RUNTIME = ROOT / "artifacts/cloud/runtime"


def local_env():
    values = {}
    for line in (RUNTIME / "service.env").read_text(encoding="utf-8").splitlines():
        if "=" in line:
            key, value = line.split("=", 1)
            values[key] = value
    return values


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--serve", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    if (RUNTIME / "server-process.json").exists():
        parser.error("process receipt exists; inspect it before starting another service")
    if not args.serve:
        proc = subprocess.Popen([sys.executable, str(Path(__file__).resolve()), "--serve"], cwd=ROOT,
            stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
            creationflags=subprocess.CREATE_NO_WINDOW if os.name == "nt" else 0)
        print(json.dumps({"supervisor_pid":proc.pid,"status":"starting"}))
        return
    keys = credentials()
    if not all(keys.get(k) for k in ("DEEPSEEK_API_KEY", "SILICONFLOW_API_KEY")):
        parser.error("missing local provider credentials")
    env = dict(os.environ)
    env.update(local_env())
    env.update(keys)
    env.update({"DB_DRIVER": "postgres", "DB_HOST": "127.0.0.1", "DB_PORT": "55442", "DB_USER": "evalops", "DB_PASSWORD": env["POSTGRES_PASSWORD"], "DB_NAME": "evalops_cloud",
                "RETRIEVE_DRIVER": "postgres", "REDIS_ADDR": "127.0.0.1:56383", "REDIS_DB": "0", "REDIS_PREFIX": "evalops-cloud-pilot", "WEKNORA_REDIS_NAMESPACE": "evalops-cloud-pilot",
                "SERVER_HOST": "127.0.0.1", "SERVER_PORT": "18086", "STORAGE_TYPE": "local", "LOCAL_STORAGE_BASE_DIR": str(RUNTIME / "files"),
                "BUILTIN_MODELS_CONFIG": str(ROOT / "config/evalops-cloud-models.yaml"), "BATCH_EMBED_SIZE": "8", "GIN_MODE": "release",
                "JIEBA_DICT_DIR": "C:/Users/Zherui/.codex/tmp/evalops-tools/gopath/pkg/mod/github.com/yanyiwu/gojieba@v1.4.7/deps/cppjieba/dict",
                "DUCKDB_SKIP_EXTENSION_LOAD": "1", "OLLAMA_OPTIONAL": "true", "NEO4J_ENABLE": "false", "WEKNORA_MEMORY_EVAL_MODEL": "",
                "LOG_FORMAT": "%d %level %traceId %msg", "LOG_LEVEL": "info", "LOG_PATH": "",
                "WEKNORA_CODE_COMMIT": subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()})
    # Server startup and provider request loggers redact credentials; stderr is
    # retained locally for evidence, never echoed to the tool console.
    with (RUNTIME / "server.log").open("wb") as log:
        proc = subprocess.Popen([str(RUNTIME / "weknora-server.exe")], cwd=ROOT, env=env,
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                creationflags=subprocess.CREATE_NO_WINDOW if os.name == "nt" else 0)
    receipt = {"supervisor_pid": os.getpid(), "pid": proc.pid, "host": "http://127.0.0.1:18086", "code_commit": env["WEKNORA_CODE_COMMIT"], "credential_values_logged": False}
    (RUNTIME / "server-process.json").write_text(json.dumps(receipt, indent=2)+"\n", encoding="utf-8")
    secrets = [v.encode() for k, v in {**local_env(), **keys}.items() if v]
    with (RUNTIME / "server.log").open("ab", buffering=0) as log:
        for line in iter(proc.stdout.readline, b""):
            for secret in secrets:
                line = line.replace(secret, b"[REDACTED]")
            log.write(line)
    (RUNTIME / "server-exit.json").write_text(json.dumps({"exit_code":proc.wait()}),encoding="utf-8")


if __name__ == "__main__":
    main()
