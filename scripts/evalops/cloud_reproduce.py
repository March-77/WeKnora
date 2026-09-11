"""One-command clean local deployment and real cloud-chain reproduction.

Uses fresh PostgreSQL/Redis volumes and the existing cumulative campaign.
Provider credentials are read only by the dedicated cloud_service process.
Does not commit, publish, replace an existing deployment, or delete volumes.
"""
import argparse
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import sys
import time
import urllib.request

import psycopg

from campaign import reserve
from datasets import canonical, digest
from suite import ROOT, smoke_chain_errors


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--execute', action='store_true', required=True)
    p.add_argument('--output', type=Path, required=True)
    p.add_argument('--input', type=Path, required=True, help='Existing locked public-quality-v2 bundle')
    p.add_argument('--budget', type=Path, required=True)
    p.add_argument('--campaign', type=Path, required=True)
    p.add_argument('--stage', choices=['quick', 'recovery'], required=True)
    p.add_argument('--database-port', type=int, default=55443)
    p.add_argument('--redis-port', type=int, default=56384)
    p.add_argument('--server-port', type=int, default=18088)
    a = p.parse_args()
    out = a.output.resolve()
    if not out.is_relative_to((ROOT / 'artifacts/cloud').resolve()) or out.exists():
        p.error('use a new output directory inside this workspace artifacts/cloud')
    if len({a.database_port, a.redis_port, a.server_port}) != 3 or any(not 1024 <= x <= 65535 for x in (a.database_port, a.redis_port, a.server_port)):
        p.error('three distinct nonprivileged ports required')
    for port in (a.database_port, a.redis_port, a.server_port):
        with socket.socket() as connection:
            if connection.connect_ex(('127.0.0.1', port)) == 0:
                p.error('a requested isolated port is already listening')
    source = a.input.resolve(strict=True)
    config = json.loads((source / 'benchmark.yaml').read_text())
    lock = json.loads((source / 'dataset.lock.json').read_text())
    if config.get('qualityProtocol') != 'public-quality-v2':
        p.error('explicit public-quality-v2 bundle required')
    for name in ('dataset.jsonl', 'fixtures.jsonl'):
        if digest((source / name).read_bytes()) != lock['sha256'][name]:
            p.error('locked bundle content mismatch')
    budgets = json.loads(a.budget.read_text())
    budget = {**budgets.get('default', budgets), **budgets.get('datasets', {}).get(lock['dataset'], {})}
    if budget.get('allowPaid') is not True or budget.get('currency') != 'CNY':
        p.error('explicit CNY remote budget required')
    existing = ROOT / 'artifacts/cloud/runtime'
    build = json.loads((existing / 'server-build.json').read_text())
    for name, key in [('weknora-server.exe', 'sha256'), ('weknora.exe', 'cli_sha256')]:
        if digest((existing / name).read_bytes()) != build[key]:
            p.error('binary does not match build receipt')
    out.mkdir(parents=True)
    runtime = out / 'runtime'; runtime.mkdir()
    namespace = 'weknora-evalops-repro-' + secrets.token_hex(4)
    # No provider key enters this orchestration process or Docker.
    env = {k: v for k, v in os.environ.items() if k not in ('DEEPSEEK_API_KEY', 'SILICONFLOW_API_KEY', 'ALIYUN_API_KEY', 'WEKNORA_MEMORY_EVAL_MODEL', 'WEKNORA_API_KEY')}
    infrastructure = {'POSTGRES_PASSWORD': secrets.token_urlsafe(32), 'JWT_SECRET': secrets.token_urlsafe(48), 'SYSTEM_AES_KEY': secrets.token_hex(16)}
    (runtime / 'service.env').write_text(''.join(k+'='+v+'\n' for k, v in infrastructure.items()), encoding='utf-8')
    (runtime / 'admin.json').write_bytes(canonical({'email': namespace+'@example.invalid', 'username': 'evalops-reproduction', 'password': secrets.token_urlsafe(21)}))
    for name in ('weknora-server.exe', 'weknora.exe', 'server-build.json'):
        shutil.copy2(existing / name, runtime / name)
    compose = f'''name: {namespace}
services:
  postgres:
    image: paradedb/paradedb:v0.22.2-pg17
    environment:
      POSTGRES_USER: evalops
      POSTGRES_PASSWORD: ${{POSTGRES_PASSWORD:?local runtime secret required}}
      POSTGRES_DB: evalops_cloud
    ports: ["127.0.0.1:{a.database_port}:5432"]
    volumes: ["postgres:/var/lib/postgresql/data"]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U evalops -d evalops_cloud"]
      interval: 2s
      timeout: 2s
      retries: 30
  redis:
    image: redis:7-alpine
    ports: ["127.0.0.1:{a.redis_port}:6379"]
    volumes: ["redis:/data"]
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 2s
      timeout: 2s
      retries: 30
volumes:
  postgres:
  redis:
'''
    compose_file = out / 'compose.yaml'; compose_file.write_text(compose, encoding='utf-8')
    def command(argv, filename):
        with (out / filename).open('xb') as log:
            return subprocess.run([str(x) for x in argv], cwd=ROOT, env=env, stdout=log, stderr=subprocess.STDOUT).returncode
    allocation = reserve(a.campaign, a.stage, str((out/'result').resolve()), budget)
    (out/'allocation.json').write_bytes(canonical(allocation))
    assert command(['docker', 'compose', '-f', compose_file, '--env-file', runtime/'service.env', 'up', '-d', '--wait', '--wait-timeout', '120'], 'infrastructure.log') == 0
    # pg_isready may briefly observe initdb's temporary local server before the
    # final TCP listener is ready. Verify the actual application connection.
    for attempt in range(60):
        try:
            with psycopg.connect(host='127.0.0.1', port=a.database_port, dbname='evalops_cloud', user='evalops', password=infrastructure['POSTGRES_PASSWORD'], connect_timeout=2) as ready_db:
                ready_db.execute('SELECT 1')
            break
        except psycopg.OperationalError:
            time.sleep(1)
    else:
        raise RuntimeError('isolated PostgreSQL TCP listener did not become ready')
    with psycopg.connect(host='127.0.0.1', port=a.database_port, dbname='evalops_cloud', user='evalops', password=infrastructure['POSTGRES_PASSWORD'], options='-c default_transaction_read_only=on') as db, db.cursor() as c:
        c.execute("SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('evaluation_runs','tenants','model_call_ledgers')")
        assert c.fetchone()[0] == 0, 'database was not clean'
    with socket.create_connection(('127.0.0.1', a.redis_port), timeout=5) as redis:
        redis.sendall(b'*1\r\n$6\r\nDBSIZE\r\n'); assert redis.recv(1024).strip() == b':0'
    (out/'fresh-state.json').write_bytes(canonical({'database_application_tables_before_start':0,'redis_keys_before_start':0,'namespace':namespace,'ports':[a.database_port,a.redis_port,a.server_port],'volume_reuse':False}))
    assert command([sys.executable, ROOT/'scripts/evalops/cloud_service.py', '--runtime-dir', runtime, '--database-port', a.database_port, '--redis-port', a.redis_port, '--server-port', a.server_port, '--namespace', namespace], 'service-launch.log') == 0
    host = f'http://127.0.0.1:{a.server_port}'
    for attempt in range(120):
        try:
            with urllib.request.urlopen(host+'/health', timeout=2) as response:
                if response.status == 200: break
        except Exception:
            time.sleep(1)
    else:
        raise RuntimeError('isolated service did not become healthy within 120 seconds')
    import cloud_bootstrap
    cloud_bootstrap.RUNTIME = runtime; cloud_bootstrap.HOST = host
    cloud_bootstrap.main()
    for line in (runtime/'client.env').read_text().splitlines():
        k,v=line.split('=',1); assert k in ('WEKNORA_API_KEY','WEKNORA_HOST');env[k]=v;os.environ[k]=v
    bundle=out/'bundle';bundle.mkdir()
    for name in ('dataset.jsonl','fixtures.jsonl','dataset.lock.json'):shutil.copy2(source/name,bundle/name)
    config['name']='clean-reproduction-'+config['name'];config['budget']=budget
    (bundle/'benchmark.yaml').write_bytes(canonical(config))
    code=command([runtime/'weknora.exe','eval','run','--config',bundle/'benchmark.yaml','--wait','--timeout','30m','--output',out/'result','--format','json'],'evaluation.log')
    from collect import collect
    result=json.loads((out/'result/run.json').read_text());run=result['run'];details=collect(run['id'],out/'evidence')
    chain_errors=smoke_chain_errors(details)
    with psycopg.connect(host='127.0.0.1', port=a.database_port, dbname='evalops_cloud', user='evalops', password=infrastructure['POSTGRES_PASSWORD'], options='-c default_transaction_read_only=on') as db, db.cursor() as c:
        c.execute('SELECT version,dirty FROM schema_migrations');migration=c.fetchall()
        counts={}
        for table in ('knowledge_bases','knowledges','chunks'):
            c.execute('SELECT count(*) FROM '+table+' WHERE deleted_at IS NULL');counts[table]=c.fetchone()[0]
    receipt={'run_id':run['id'],'status':run['status'],'completed':run['completed_cases'],'total':run['total_cases'],'failed':run['failed_cases'],'cli_exit_code':code,'quality_gate':result['gate']['status'],'quality_pass_claimed':False,'chain_errors':chain_errors,'migration':migration,'active_resources_after':counts,'source_snapshot_sha256':build['source_snapshot_sha256'],'binary_sha256':build['sha256'],'campaign_allocation':allocation,'fresh_state':'fresh-state.json','scope':'clean DB/Redis, auto migration, fixed remote models, real HTTP/CLI, pagination and cleanup; no baseline transplanted from another database'}
    (out/'reproduction-receipt.json').write_bytes(canonical(receipt))
    assert run['status']=='succeeded' and run['completed_cases']==run['total_cases'] and not chain_errors
    assert all(not row[1] for row in migration) and all(n==0 for n in counts.values())
    print(json.dumps(receipt))


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        # Raw HTTP/auth/DSN exceptions may contain private material.
        print(json.dumps({'status':'failed','error_type':type(error).__name__,'action':'inspect retained local output; do not rerun against existing output'}))
        raise SystemExit(2)
