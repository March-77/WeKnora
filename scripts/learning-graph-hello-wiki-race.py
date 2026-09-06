#!/usr/bin/env python3
"""Gate an actual Wiki worker write in the dedicated prototype, then clear.

Run after the browser has produced a nonempty learning profile. Reparse one
of the three actual documents. A SHARE table lock permits profile/Wiki reads
but holds the real worker's INSERT/UPDATE. No model response is mocked.
"""
import importlib.util
import json
import hashlib
from pathlib import Path
import subprocess
import time
import urllib.error
from datetime import datetime, timezone

ROOT = Path(__file__).resolve().parents[1]


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, ROOT / 'scripts' / filename)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def now():
    return datetime.now(timezone.utc).isoformat()


def main():
    p = load('practice', 'learning-graph-hello-practice.py')
    lg = load('lifecycle', 'learning-graph.py')
    config = p.configure(lambda ap: ap.add_argument('--document', required=True))
    base = f'knowledgebase/{p.KB}/learning/'
    command = [str(x) for x in lg.compose('exec', '-T', 'postgres', 'psql',
               '-U', 'learning_graph', '-d', 'weknora_learning_graph', '-v', 'ON_ERROR_STOP=1')]
    def sql(query):
        return subprocess.check_output(command + ['-At', '-c', query], text=True).strip()
    def save(name, data):
        (p.OUT / name).write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding='utf-8')
    report = {'status': 'running', 'started_at': now(), 'kb': p.KB,
              'commit': subprocess.check_output(['git','rev-parse','HEAD'],cwd=ROOT,text=True).strip(),
              'dirty': bool(subprocess.check_output(['git','status','--porcelain'],cwd=ROOT,text=True).strip()),
              'script_sha256': hashlib.sha256(Path(__file__).read_bytes()).hexdigest(),
              'gate': 'SHARE lock on wiki_pages; ordinary SELECT remains possible',
              'classification': 'real model/Wiki process acceptance, not efficacy'}
    before = p.request(base + 'export')
    assert before['evidence'] and before['sessions'], 'First complete formative browser practice'
    old_session = p.request(base + 'sessions', 'POST', {'node_slug':config.stack_slug})['data']['id']
    docs = p.request(f'knowledge-bases/{p.KB}/knowledge')['data']
    assert any(d['id'] == config.document and d['file_name'] in ['array.md','linked_list.md','stack.md'] for d in docs)
    save('wiki-race-before.json', before)
    lock = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                            stderr=subprocess.STDOUT, text=True, bufsize=1)
    try:
        lock.stdin.write("BEGIN; SET LOCAL idle_in_transaction_session_timeout='240s'; SET LOCAL lock_timeout='5s'; DO $$ BEGIN IF current_database()<>'weknora_learning_graph' THEN RAISE EXCEPTION 'wrong database'; END IF; END $$; LOCK TABLE wiki_pages IN SHARE MODE; SELECT 'GATE_PID:' || pg_backend_pid();\n\\echo WIKI_GATE_READY\n")
        lock.stdin.flush()
        gate_pid = None
        for line in lock.stdout:
            if line.strip().startswith('GATE_PID:'):
                gate_pid = int(line.strip().split(':')[1])
            if 'WIKI_GATE_READY' in line:
                break
        else:
            raise RuntimeError('Wiki gate was not acquired')
        assert gate_pid, 'Missing gate backend PID'
        report['gate_pid'] = gate_pid
        report['gate_acquired_at'] = now()
        report['reparse_submitted_at'] = now()
        report['reparse'] = p.request(f'knowledge/{config.document}/reparse', 'POST', {})
        # Do not retain SQL literals (may include model text). Prove the PID,
        # query start, relation lock mode, and blocker; restrict to this DB.
        query = """SELECT COALESCE(json_agg(json_build_object('pid',a.pid,'query_start',a.query_start,
          'state',a.state,'wait_event_type',a.wait_event_type,'wait_event',a.wait_event,
          'operation',split_part(ltrim(a.query),' ',1),'relation','wiki_pages',
          'lock_mode',l.mode,'blockers',pg_blocking_pids(a.pid))), '[]'::json)
          FROM pg_stat_activity a JOIN pg_locks l ON a.pid=l.pid
          WHERE a.datname='weknora_learning_graph' AND a.wait_event_type='Lock'
          AND NOT l.granted AND l.relation='wiki_pages'::regclass""" + f" AND {gate_pid} = ANY(pg_blocking_pids(a.pid))"
        deadline = time.monotonic() + 180
        while time.monotonic() < deadline:
            waiting = json.loads(sql(query))
            if waiting:
                break
            time.sleep(1)
        else:
            raise AssertionError('No real Wiki write reached the gate; this run is NOT a pass')
        report['worker_wait_observed_at'], report['waiting_worker'] = now(), waiting
        assert any(w['lock_mode'] == 'RowExclusiveLock' for w in waiting), waiting
        report['clear_submitted_at'] = now()
        report['clear'] = p.request(base + 'profile', 'DELETE')
        report['clear_committed_at'] = now()
        # Critical assertion: actual Wiki write is STILL waiting after clear.
        report['waiting_after_clear'] = json.loads(sql(query))
        assert report['waiting_after_clear'], 'Gate released before clear completed'
        immediate = p.request(base + 'export')
        save('wiki-race-immediate.json', immediate)
        assert not immediate['evidence'] and not immediate['sessions']
        assert immediate['profile']['generation'] == before['profile']['generation'] + 1
        report['released_at'] = now()
        lock.stdin.write('ROLLBACK;\n\\q\n'); lock.stdin.flush(); lock.wait(timeout=10)
        print('Real Wiki worker observed waiting; profile clear committed; worker released.', flush=True)
        deadline = time.monotonic() + 240
        stable = 0
        while time.monotonic() < deadline:
            documents = p.request(f'knowledge-bases/{p.KB}/knowledge')['data']
            target = next(d for d in documents if d['id'] == config.document)
            # completed includes Wiki post-processing; assert consecutive reads.
            stable = stable + 1 if target['parse_status'] == 'completed' else 0
            if stable >= 3:
                break
            if target['parse_status'] == 'failed':
                raise AssertionError('Actual reparse failed')
            time.sleep(2)
        else:
            raise AssertionError('Wiki task did not complete')
        report['document_completed_at'] = now()
        report['documents'] = [{'id':d['id'],'file_name':d['file_name'],'parse_status':d['parse_status']} for d in documents]
        for delay in [0, 5, 10]:
            if delay:
                time.sleep(delay)
            result = p.request(base + 'export')
            assert not result['evidence'] and not result['sessions']
            assert result['profile']['generation'] == immediate['profile']['generation']
            assert not ({r['id'] for r in before['recommendations']} & {r['id'] for r in result['recommendations']}), 'Old recommendation records restored'
            assert all(s['status'] == 'unknown' and s['confidence'] == 0 for s in result['states'])
            save(f'wiki-race-readback-{delay}.json', result)
            report.setdefault('readbacks', []).append({'at':now(),'delay_seconds':delay,
                'evidence':len(result['evidence']),'sessions':len(result['sessions']),
                'states':len(result['states'])})
        try:
            p.request(base + f'sessions/{old_session}/complete','POST',{'answers':{'peek':0,'pop':1,'size':0,'next':0}})
            raise AssertionError('Old session accepted')
        except urllib.error.HTTPError as exc:
            assert exc.code in (404,409), exc.code
            report['old_session_status'] = exc.code
        pages = p.request(f'knowledgebase/{p.KB}/wiki/pages?page_size=100')['pages']
        assert any(config.document in '|'.join(pg.get('source_refs') or []) for pg in pages), 'Normal generated Wiki output missing'
        save('wiki-race-generated-pages.json', pages)
        report['normal_wiki_pages'] = len(pages)
        report['status'] = 'passed'
        print('PASS: real Wiki completed; old evidence/session/mastery not restored; normal Wiki retained.', flush=True)
    except Exception as exc:
        report['failure_reason'] = str(exc)
        raise
    finally:
        if lock.poll() is None:
            lock.stdin.close()
            try:
                lock.wait(timeout=10)
            except subprocess.TimeoutExpired:
                lock.terminate()
        report['finished_at'] = now()
        if report['status'] == 'running':
            report['status'] = 'failed'
        save('wiki-race-result.json', report)


if __name__ == '__main__':
    main()
