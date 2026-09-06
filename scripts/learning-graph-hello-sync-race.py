#!/usr/bin/env python3
"""Hold a real memory read, clear via HTTP, then release and audit stale writes.

Only the dedicated prototype database is locked. The transaction is bounded and
always rolled back/closed. The browser clear is separately recorded; this is a controlled HTTP race.
"""
import importlib.util
import concurrent.futures
import json
import subprocess
import time
import urllib.request
import urllib.error
from pathlib import Path
from datetime import datetime, timezone

ROOT=Path(__file__).resolve().parents[1]
def load(name,path):
    spec=importlib.util.spec_from_file_location(name,ROOT/'scripts'/path)
    m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m

def main():
    p=load('practice','learning-graph-hello-practice.py');lg=load('lg','learning-graph.py')
    command=[str(x) for x in lg.compose('exec','-T','postgres','psql','-U','learning_graph','-d','weknora_learning_graph','-v','ON_ERROR_STOP=1')]
    process=subprocess.Popen(command,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True,bufsize=1)
    started=datetime.now(timezone.utc).isoformat()
    try:
        process.stdin.write("BEGIN; SET LOCAL statement_timeout='180s'; DO $$ BEGIN IF current_database()<>'weknora_learning_graph' THEN RAISE EXCEPTION 'wrong database'; END IF; END $$; LOCK TABLE memory_items IN ACCESS EXCLUSIVE MODE;\n\\echo LG_LOCK_READY\n");process.stdin.flush()
        lines=[]
        for line in process.stdout:
            lines.append(line)
            if 'LG_LOCK_READY' in line:break
        else:raise RuntimeError('Failed to acquire controlled read gate')
        auth=json.loads((p.OUT/'private-auth.json').read_text())
        def sync():
            req=urllib.request.Request(f'http://127.0.0.1:18084/api/v1/knowledgebase/{p.KB}/learning/sync',method='POST',data=b'{}',headers={'Content-Type':'application/json','Authorization':'Bearer '+auth['token']})
            try:
                with urllib.request.urlopen(req,timeout=180) as r:return {'status':r.status,'body':json.load(r)}
            except urllib.error.HTTPError as e:return {'status':e.code,'body':json.load(e)}
        with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
            future=pool.submit(sync)
            query="SELECT json_agg(json_build_object('wait_event_type',wait_event_type,'query',query)) FROM pg_stat_activity WHERE datname='weknora_learning_graph' AND wait_event_type='Lock' AND query LIKE '%memory_items%';"
            waiting=None
            for _ in range(30):
                raw=subprocess.check_output(command+['-At','-c',query],text=True).strip()
                if raw and raw!='null': waiting=json.loads(raw);break
                time.sleep(.2)
            assert waiting,'Real sync did not reach blocked memory read'
            (p.OUT/'sync-race-waiting.json').write_text(json.dumps({'started':started,'observed_at':datetime.now(timezone.utc).isoformat(),'waiting_queries':waiting},indent=2))
            cleared=p.request(f'knowledgebase/{p.KB}/learning/profile','DELETE')
            print('Real sync blocked after generation capture; HTTP clear committed.',flush=True)
            process.stdin.write('ROLLBACK;\n\\q\n');process.stdin.flush();process.wait(timeout=10)
            result=future.result(timeout=20)
            result['clear']=cleared
            result['released_at']=datetime.now(timezone.utc).isoformat()
            result['export']=p.request(f'knowledgebase/{p.KB}/learning/export')
            (p.OUT/'sync-race-result.json').write_text(json.dumps(result,ensure_ascii=False,indent=2),encoding='utf8')
            assert result['status']==409,result['status']
            assert result['export']['evidence']==[] and result['export']['sessions']==[]
            print('PASS: released real sync returned 409; zero evidence and sessions after clear.',flush=True)
    finally:
        if process.poll() is None:
            process.stdin.close();process.wait(timeout=10)

if __name__=='__main__':main()
