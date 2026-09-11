"""Local isolated service launcher. Provider keys enter only the service env.

Run infrastructure separately with deploy/evalops-cloud.compose.yaml. This file
does not start model inference, change an existing workspace or print secrets.
"""
import argparse
import hashlib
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
    global RUNTIME
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--runtime-dir', type=Path, default=RUNTIME)
    parser.add_argument('--database-port', type=int, default=55442)
    parser.add_argument('--redis-port', type=int, default=56383)
    parser.add_argument('--server-port', type=int, default=18086)
    parser.add_argument('--namespace', default='evalops-cloud-pilot')
    parser.add_argument("--serve", action="store_true", help=argparse.SUPPRESS)
    parser.add_argument("--controlled-degradation", action="store_true",
                        help="Record and remove retrieval evidence only for evalops-degradation- named runs")
    parser.add_argument("--request-trace", action="store_true",
                        help="Record metadata-only HTTP send/first-byte events for scoped recovery requests")
    parser.add_argument("--stream-evidence", action="store_true",
                        help="Retain real SSE packets for fixed public Wiki experiment pages")
    parser.add_argument("--cache-validation-models", action="store_true",
                        help="Load isolated tenant/config variants of the same fixed cloud models")
    args = parser.parse_args()
    RUNTIME = args.runtime_dir.resolve(strict=True)
    if not RUNTIME.is_relative_to((ROOT / 'artifacts/cloud').resolve()):
        parser.error('runtime must stay inside this workspace artifacts/cloud')
    if any(not 1024 <= p <= 65535 for p in (args.database_port, args.redis_port, args.server_port)):
        parser.error('runtime ports must be in 1024..65535')
    if (RUNTIME / "server-process.json").exists():
        parser.error("process receipt exists; inspect it before starting another service")
    build = json.loads((RUNTIME / "server-build.json").read_text(encoding="utf-8"))
    actual_hash = hashlib.sha256((RUNTIME / "weknora-server.exe").read_bytes()).hexdigest()
    if build.get("sha256") != actual_hash or len(build.get("code_commit", "")) != 40:
        parser.error("server binary does not match its reviewed build receipt")
    if not args.serve:
        proc = subprocess.Popen([sys.executable, str(Path(__file__).resolve()), "--serve",
            '--runtime-dir', str(RUNTIME), '--database-port', str(args.database_port),
            '--redis-port', str(args.redis_port), '--server-port', str(args.server_port), '--namespace', args.namespace] +
            (["--controlled-degradation"] if args.controlled_degradation else []) +
            (["--request-trace"] if args.request_trace else []) +
            (["--stream-evidence"] if args.stream_evidence else []) +
            (["--cache-validation-models"] if args.cache_validation_models else []), cwd=ROOT,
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
    env.update({"DB_DRIVER": "postgres", "DB_HOST": "127.0.0.1", "DB_PORT": str(args.database_port), "DB_USER": "evalops", "DB_PASSWORD": env["POSTGRES_PASSWORD"], "DB_NAME": "evalops_cloud",
                "RETRIEVE_DRIVER": "postgres", "REDIS_ADDR": f"127.0.0.1:{args.redis_port}", "REDIS_DB": "0", "REDIS_PREFIX": args.namespace, "WEKNORA_REDIS_NAMESPACE": args.namespace,
                "SERVER_HOST": "127.0.0.1", "SERVER_PORT": str(args.server_port), "STORAGE_TYPE": "local", "LOCAL_STORAGE_BASE_DIR": str(RUNTIME / "files"),
                "BUILTIN_MODELS_CONFIG": str(ROOT / "config/evalops-cloud-models.yaml"), "BATCH_EMBED_SIZE": "8", "GIN_MODE": "release",
                "JIEBA_DICT_DIR": "C:/Users/Zherui/.codex/tmp/evalops-tools/gopath/pkg/mod/github.com/yanyiwu/gojieba@v1.4.7/deps/cppjieba/dict",
                "DUCKDB_SKIP_EXTENSION_LOAD": "1", "OLLAMA_OPTIONAL": "true", "NEO4J_ENABLE": "false", "WEKNORA_MEMORY_EVAL_MODEL": "",
                "LOG_FORMAT": "%d %level %traceId %msg", "LOG_LEVEL": "info", "LOG_PATH": "",
                "WEKNORA_CODE_COMMIT": build["code_commit"],
                "WEKNORA_SOURCE_SNAPSHOT_SHA256": build.get("source_snapshot_sha256", ""),
                "WEKNORA_WORKING_TREE_DIRTY": str(build.get("working_tree_dirty", False)).lower()})
    env["WEKNORA_EVALOPS_CONTROLLED_DEGRADATION"] = str(args.controlled_degradation).lower()
    env["WEKNORA_EVALOPS_REQUEST_TRACE"] = str(args.request_trace).lower()
    env["WEKNORA_LLM_STREAM_RAW_DUMP"] = "0"
    env["WEKNORA_LLM_STREAM_RAW_DUMP_DIR"] = str(RUNTIME / "stream-evidence") if args.stream_evidence else ""
    if args.cache_validation_models:
        path = RUNTIME / "cache-validation-models.yaml"
        if not path.is_file():
            parser.error("isolated cache validation model configuration is missing")
        env["BUILTIN_MODELS_CONFIG"] = str(path)
    # Server startup and provider request loggers redact credentials; stderr is
    # retained locally for evidence, never echoed to the tool console.
    with (RUNTIME / "server.log").open("wb") as log:
        proc = subprocess.Popen([str(RUNTIME / "weknora-server.exe")], cwd=ROOT, env=env,
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                creationflags=subprocess.CREATE_NO_WINDOW if os.name == "nt" else 0)
    receipt = {"supervisor_pid": os.getpid(), "pid": proc.pid, "host": f"http://127.0.0.1:{args.server_port}", "code_commit": env["WEKNORA_CODE_COMMIT"], "binary_sha256": actual_hash, "credential_values_logged": False}
    receipt.update({k: build[k] for k in ("working_tree_dirty", "source_snapshot_sha256") if k in build})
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
