#!/usr/bin/env python3
"""Isolated prototype lifecycle. No action is implicit; prepare runs no checks."""
import argparse
import json
import os
from pathlib import Path
import secrets
import hashlib
import shutil
import subprocess
import time
from datetime import datetime, timezone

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
    started_clock = time.monotonic()
    # Go/CGO and the test DSN are owned by the dedicated verification container.
    stamp = datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%SZ')
    out = LOCAL / 'verification' / stamp
    out.mkdir(parents=True, exist_ok=False)
    record = {'status': 'running', 'started_at': stamp, 'commit': subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=ROOT, text=True).strip(), 'dirty': bool(subprocess.check_output(['git', 'status', '--porcelain'], cwd=ROOT, text=True).strip()), 'tests_run': False,
              'tracked_diff_sha256': hashlib.sha256(subprocess.check_output(['git','diff','HEAD'],cwd=ROOT)).hexdigest()}
    try:
        run(compose('--profile', 'verification', 'build', 'go-check'))
        # Recreate only the disposable test service, never the prototype DB.
        run(compose('--profile', 'verification', 'rm', '-sf', 'postgres-test'))
        run(compose('--profile', 'verification', 'up', '-d', '--wait', 'postgres-test'))
        with (out / 'acceptance.log').open('x', encoding='utf-8') as log:
            go = compose('--profile', 'verification', 'run', '--rm', '-T', 'go-check', 'go')
            for command in [[*go,'version'],['node','--version'],[os.sys.executable,'--version'],['docker','version','--format','{{.Server.Version}}']]:
                run(command,log=log)
            record['tests_run'] = True
            run([*go, 'test', '-json', '-count=1', './internal/application/service/learning', './internal/application/repository', './internal/database', './internal/handler', './internal/middleware', './internal/router', './internal/types', './docs', './cmd/learning-graph-eval', './cmd/learning-graph-study'], log=log)
            run([*go, 'build', '-tags', 'sqlite_fts5', '-o', '/workspace/' + (out / 'weknora-lg-server').relative_to(ROOT).as_posix(), './cmd/server'], log=log)
            run([*go, 'run', './cmd/learning-graph-eval', '-fixtures', 'benchmarks/learning-graph/fixtures', '-check'], log=log)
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
        record['finished_at'] = datetime.now(timezone.utc).isoformat()
        record['duration_seconds'] = round(time.monotonic() - started_clock, 3)
        record['end_commit'] = subprocess.check_output(['git','rev-parse','HEAD'],cwd=ROOT,text=True).strip()
        record['end_dirty'] = bool(subprocess.check_output(['git','status','--porcelain'],cwd=ROOT,text=True).strip())
        if record['end_commit'] != record['commit']:
            record['status'] = 'failed_version_changed_during_verification'
        (out / 'status.json').write_text(json.dumps(record, indent=2) + '\n')
        run(compose('--profile', 'verification', 'rm', '-sf', 'postgres-test'))
        print(f'Verification artifacts: {out}')

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['prepare', 'up', 'down', 'verify', 'public-study', 'live-check', 'status'])
    args = parser.parse_args()
    if args.action == 'prepare':
        prepare(); return
    if not ENV.exists():
        raise SystemExit('Run python scripts/learning-graph.py prepare first.')
    if args.action == 'up':
        run(['npm', 'ci', '--no-audit', '--no-fund'], cwd=ROOT / 'frontend')
        run(['npm', 'run', 'build'], cwd=ROOT / 'frontend')
        run(compose('up', '-d', '--build', '--wait', '--wait-timeout', '240'))
        print('Prototype: http://127.0.0.1:18085; API: http://127.0.0.1:18084. For real textbook replay see demo/REPLAY.md; configure a model in your isolated account.')
    elif args.action == 'verify':
        verify()
    elif args.action == 'public-study':
        public = LOCAL / 'public-data'
        required = [public/'EdNet-KT1.zip', public/'contents/contents/questions.csv', public/'RSS-500.ttl']
        if not all(p.is_file() for p in required):
            raise SystemExit('Download publisher files first: see benchmarks/learning-graph/study/DATA.md')
        out = LOCAL / 'public-study' / datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%SZ')
        out.mkdir(parents=True, exist_ok=False)
        # A Windows worktree .git pointer cannot resolve inside the Linux mount.
        # Preserve host provenance instead of silently accepting "unavailable".
        tracked = subprocess.check_output(['git','ls-files','-z'],cwd=ROOT).decode().split('\0')
        trace = {'commit': subprocess.check_output(['git','rev-parse','HEAD'],cwd=ROOT,text=True).strip(),
                 'dirty': bool(subprocess.check_output(['git','status','--porcelain'],cwd=ROOT)),
                 'tracked_files_sha256': {p:hashlib.sha256((ROOT/p).read_bytes()).hexdigest() for p in tracked if p and (ROOT/p).is_file()},
                 'command':'python scripts/learning-graph.py public-study',
                 'container_git_limitation':'Use this host manifest when report.commit is unavailable in Linux mounted Windows worktree.'}
        (out/'execution.json').write_text(json.dumps(trace,indent=2),encoding='utf-8')
        with (out/'execution.log').open('x',encoding='utf-8') as log:
            run([os.sys.executable,'-m','pip','install','--target',LOCAL/'python-packages','rdflib==7.1.4','--disable-pip-version-check'],log=log)
            run([os.sys.executable,'scripts/learning-graph-ednet.py','--archive',required[0],'--questions',required[1],'--output',out/'ednet'],log=log)
            run([os.sys.executable,'scripts/learning-graph-n3.py','--source',required[2],'--output',out/'n3'],log=log)
            run(compose('--profile','verification','build','go-check'),log=log)
            for source in ('ednet','n3'):
                for split in ('development','test'):
                    dataset=(out/source/(split+'.json')).relative_to(ROOT).as_posix()
                    report=(out/source/(split+'-report.json')).relative_to(ROOT).as_posix()
                    run(compose('--profile','verification','run','--rm','-T','go-check','go','run','./cmd/learning-graph-study','-input',dataset,'-output',report),log=log)
                run([os.sys.executable,'scripts/learning-graph-intervals.py',out/source/'test-report.json','--output',out/source/'intervals.json'],log=log)
        print(f'Public offline evidence: {out}; no causal learning gain established.')
    elif args.action == 'live-check':
        run([os.sys.executable,'scripts/learning-graph-live-check.py'])
    elif args.action == 'down':
        run(compose('down'))  # Keep all prototype data; no volume deletion mode.
    else:
        run(compose('ps'))

if __name__ == '__main__':
    main()
