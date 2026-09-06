#!/usr/bin/env python3
"""Isolated prototype lifecycle. No action is implicit; prepare runs no checks."""
import argparse
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
from datetime import datetime, timezone
from urllib.parse import quote

ROOT = Path(__file__).resolve().parents[1]
LOCAL = ROOT / '.local' / 'learning-graph'
ENV = LOCAL / 'compose.env'
PROJECT = 'weknora-learning-graph'

def run(args, cwd=ROOT, env=None, log=None):
    # Lists, never shell interpolation; native Windows npm is resolved explicitly.
    args = [str(x) for x in args]
    args[0] = shutil.which(args[0]) or args[0]
    if log:
        log.write('\n$ ' + ' '.join(args) + '\n'); log.flush()
    subprocess.run(args, cwd=cwd, env=env, check=True, stdout=log, stderr=subprocess.STDOUT if log else None)

def prepare():
    LOCAL.mkdir(parents=True, exist_ok=True)
    if not ENV.exists():
        values = {'LG_DB_PASSWORD': secrets.token_urlsafe(24), 'LG_JWT_SECRET': secrets.token_urlsafe(48), 'LG_AES_KEY': secrets.token_hex(16)}
        with ENV.open('x', encoding='utf-8') as handle:
            handle.write(''.join(f'{key}={value}\n' for key, value in values.items()))
        ENV.chmod(0o600)
    print(f'Prepared {ENV}; no services, tests or models started.')

def compose(*args):
    return ['docker', 'compose', '--project-name', PROJECT, '--project-directory', ROOT,
            '--env-file', ENV, '-f', ROOT / 'docker' / 'compose.learning-graph.yaml', *args]

def verify():
    # No caller-provided DSN is honored by this entry point.
    env = os.environ.copy()
    values = dict(line.split('=', 1) for line in ENV.read_text().splitlines() if '=' in line)
    password = quote(values['LG_DB_PASSWORD'], safe='')
    env['WEKNORA_TEST_POSTGRES_DSN'] = f'postgres://learning_graph:{password}@127.0.0.1:15485/weknora_learning_graph_test?sslmode=disable&options=-c%20app.skip_embedding%3Dtrue'
    stamp = datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%SZ')
    out = LOCAL / 'verification' / stamp
    out.mkdir(parents=True, exist_ok=False)
    record = {'status': 'running', 'started_at': stamp, 'commit': subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=ROOT, text=True).strip(), 'tests_run': True}
    try:
        # Recreate only the disposable test service, never the prototype DB.
        run(compose('--profile', 'verification', 'rm', '-sf', 'postgres-test'))
        run(compose('--profile', 'verification', 'up', '-d', '--wait', 'postgres-test'))
        with (out / 'acceptance.log').open('x', encoding='utf-8') as log:
            run(['go', 'test', '-count=1', './internal/application/service/learning', './internal/application/repository', './internal/database', './internal/handler', './internal/middleware', './internal/router', './internal/types', './docs', './cmd/learning-graph-eval', './cmd/learning-graph-study'], env=env, log=log)
            run(['go', 'build', '-tags', 'sqlite_fts5', '-o', out / 'weknora-lg-server', './cmd/server'], env=env, log=log)
            run(['go', 'run', './cmd/learning-graph-eval', '-fixtures', 'benchmarks/learning-graph/fixtures', '-check'], env=env, log=log)
            run([os.sys.executable, 'scripts/check-learning-graph-assets.py'], log=log)
            for folder, commands in [('frontend', ['test', 'check-i18n', 'type-check', 'build']), ('website-docs', ['check', 'build'])]:
                run(['npm', 'ci', '--no-audit', '--no-fund'], cwd=ROOT / folder, log=log)
                for command in commands:
                    run(['npm', 'run', command], cwd=ROOT / folder, log=log)
            run([os.sys.executable, '-m', 'unittest', 'discover', '-s', 'scripts', '-p', 'test_learning_graph_*.py'], log=log)
        record['status'] = 'passed_engineering_checks_only'
    except Exception:
        record['status'] = 'failed'
        raise
    finally:
        (out / 'status.json').write_text(json.dumps(record, indent=2) + '\n')
        run(compose('--profile', 'verification', 'rm', '-sf', 'postgres-test'))
        print(f'Verification artifacts: {out}')

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['prepare', 'up', 'down', 'verify', 'status'])
    args = parser.parse_args()
    if args.action == 'prepare':
        prepare(); return
    if not ENV.exists():
        raise SystemExit('Run python scripts/learning-graph.py prepare first.')
    if args.action == 'up':
        run(['npm', 'ci', '--no-audit', '--no-fund'], cwd=ROOT / 'frontend')
        run(['npm', 'run', 'build'], cwd=ROOT / 'frontend')
        run(compose('up', '-d', '--build'))
        print('Prototype: http://127.0.0.1:18085; API: http://127.0.0.1:18084. Import demo pages with the documented local seeder; no model is required.')
    elif args.action == 'verify':
        verify()
    elif args.action == 'down':
        run(compose('down'))  # Keep all prototype data; no volume deletion mode.
    else:
        run(compose('ps'))

if __name__ == '__main__':
    main()
