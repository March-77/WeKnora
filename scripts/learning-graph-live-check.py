#!/usr/bin/env python3
"""Real HTTP isolation/feedback checks against ONLY the isolated localhost demo.

Creates disposable accounts, KBs and share fixtures in weknora_learning_graph.
Never calls a model, sends invitations, or touches any other Docker project.
"""
import concurrent.futures
import importlib.util
import json
import secrets
import subprocess
import urllib.request
import urllib.error
import uuid
from datetime import datetime, timezone
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
spec=importlib.util.spec_from_file_location('lg',ROOT/'scripts/learning-graph.py')
lg=importlib.util.module_from_spec(spec);spec.loader.exec_module(lg)

def sql(statement):
    guard="DO $$ BEGIN IF current_database() <> 'weknora_learning_graph' THEN RAISE EXCEPTION 'wrong database'; END IF; END $$;"
    subprocess.run([str(x) for x in lg.compose('exec','-T','postgres','psql','-U','learning_graph','-d','weknora_learning_graph','-v','ON_ERROR_STOP=1')],input=guard+statement,text=True,check=True,stdout=subprocess.DEVNULL)

def main():
    out=lg.LOCAL/'live-check'/datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%SZ');out.mkdir(parents=True)
    records=[];tests=[]
    def request(path, method='GET', data=None, token=None, expected=(200,201)):
        h={'Content-Type':'application/json'}
        if token:h['Authorization']='Bearer '+token
        req=urllib.request.Request('http://127.0.0.1:18084/api/v1/'+path,method=method,headers=h,data=json.dumps(data).encode() if data is not None else None)
        try:
            with urllib.request.urlopen(req,timeout=30) as r:status=r.status;body=json.load(r)
        except urllib.error.HTTPError as e:status=e.code;body=json.load(e)
        records.append(dict(path=path,method=method,status=status))
        assert status in expected,(path,status,body)
        return body
    def mark(name): tests.append(name);print('PASS',name,flush=True)
    auth=[]
    try:
        for who in ('alice','bob','carol'):
            suffix=uuid.uuid4().hex[:10]
            credentials=dict(username='lg_'+who+'_'+suffix,email='lg-'+suffix+'@example.test',password=secrets.token_urlsafe(24))
            request('auth/register','POST',credentials)
            a=request('auth/login','POST',dict(email=credentials['email'],password=credentials['password']))
            auth.append(a)
        # Tokens and credentials remain private and are never emitted to logs.
        (out/'private-auth.json').write_text(json.dumps(auth))
        a,b,c=auth;ta=a['token'];tb=b['token'];tc=c['token']
        tenant=a['active_tenant']['id'];ct=c['active_tenant']['id'];uid=a['user']['id'];bid=b['user']['id'];cid=c['user']['id']
        sql(f"INSERT INTO tenant_members(user_id,tenant_id,role,status,joined_at,created_at,updated_at) VALUES ('{bid}',{tenant},'viewer','active',NOW(),NOW(),NOW());")
        bs=request('auth/switch-tenant','POST',{'tenant_id':tenant},tb);tb=bs['token']
        kb=request('knowledge-bases','POST',dict(name='LG disposable permission fixture',type='document',indexing_strategy=dict(wiki_enabled=True,vector_enabled=False,keyword_enabled=False,graph_enabled=False),wiki_config=dict(auto_ingest=False)),ta)['data']['id']
        subprocess.run(['python',str(ROOT/'scripts/learning-graph-seed.py'),'--kb',kb],cwd=ROOT,check=True,stdout=subprocess.DEVNULL)
        base=f'knowledgebase/{kb}/learning/'
        def call(path='',method='GET',data=None,token=ta,expected=(200,201)):return request(base+path,method,data,token,expected)
        profile=call('profile');assert profile['summary']['mastered']==0
        assert profile['summary']['total']==3,profile
        mark('profile contains exactly 3 objectives; index excluded')
        for suffix in ('profile','evidence','recommendations','export'):
            call(suffix,token=tc,expected=(403,404))
        mark('foreign tenant without share denied on all read/export endpoints')
        for field in ('tenant_id','subject_id','weight','mapping_score','profile_generation'):
            call('evidence','POST',{'node_slug':'lg/basics','evidence_type':'document_view',field:999},expected=(400,))
        mark('caller-controlled scope and scoring fields rejected')
        ev=call('evidence','POST',dict(node_slug='lg/basics',evidence_type='document_view',idempotency_key='same'))
        # Payload nesting follows production handler, no assumed success shape.
        before=call('evidence');eid=before['data'][0]['id']
        call('evidence','POST',dict(node_slug='lg/basics',evidence_type='document_view',idempotency_key='same'))
        assert call('evidence')['total']==before['total']
        assert call('evidence',token=tb)['total']==0
        call('evidence/'+eid,'DELETE',token=tb,expected=(404,))
        assert call('export',token=tb)['evidence']==[]
        mark('idempotency and same-tenant user read/export/delete isolation')
        # Real share fixture across the two disposable tenants; no invitation.
        org=str(uuid.uuid4());share=str(uuid.uuid4())
        sql(f"INSERT INTO organizations(id,name,owner_id,owner_tenant_id,invite_code,created_at,updated_at) VALUES ('{org}','LG test only','{uid}',{tenant},'{uuid.uuid4().hex}',NOW(),NOW());"
            f"INSERT INTO organization_tenant_members(id,organization_id,tenant_id,role,representative_user_id) VALUES ('{uuid.uuid4()}','{org}',{tenant},'admin','{uid}'),('{uuid.uuid4()}','{org}',{ct},'viewer','{cid}');"
            f"INSERT INTO kb_shares(id,knowledge_base_id,organization_id,shared_by_user_id,source_tenant_id,permission,created_at,updated_at) VALUES ('{share}','{kb}','{org}','{uid}',{tenant},'viewer',NOW(),NOW());")
        call('profile',token=tc)
        call('evidence','POST',dict(node_slug='lg/basics',evidence_type='document_view',idempotency_key='shared-c'),tc)
        exp=call('export',token=tc)
        stored = subprocess.check_output([str(x) for x in lg.compose('exec','-T','postgres','psql','-U','learning_graph','-d','weknora_learning_graph','-At','-c',f"SELECT count(*) FROM learning_profiles WHERE knowledge_base_id='{kb}' AND tenant_id={ct} AND subject_id='web_user:{cid}';")],text=True).strip()
        assert stored=='1',stored
        assert len(exp['evidence'])==1 and exp['evidence'][0]['id']!=eid
        mark('shared KB stores profile under caller tenant and user')
        old=call('sessions','POST',{'node_slug':'lg/basics'},tc)['data']['id']
        sql(f"UPDATE kb_shares SET deleted_at=NOW() WHERE id='{share}';")
        for suffix in ('profile','export','recommendations'):
            call(suffix,token=tc,expected=(403,404))
        call('sessions/'+old+'/complete','POST',{'answers':{'recall':0,'precision':1,'rerank':0,'click':1}},tc,expected=(403,404))
        call('profile','DELETE',token=tc,expected=(403,404))
        mark('revoked share denies late answer, read, export and delete')
        # Quiz outcomes and repeated version cannot manufacture new evidence.
        session=call('sessions','POST',{'node_slug':'lg/basics'})['data']
        assert all('answer' not in q for q in session['quiz']['questions'])
        answers={'recall':0,'precision':1,'rerank':0,'click':1}
        call('sessions/'+session['id']+'/complete','POST',{'answers':{'recall':None}},expected=(400,))
        result=call('sessions/'+session['id']+'/complete','POST',{'answers':answers})['data']
        assert result['state']['status']=='mastered',result
        assert any(r['node_slug']=='lg/vector' for r in result['recommendations'])
        count=call('evidence')['total']
        repeat=call('sessions','POST',{'node_slug':'lg/basics'})['data']['id']
        call('sessions/'+repeat+'/complete','POST',{'answers':answers})
        assert call('evidence')['total']==count
        call('sessions/'+repeat+'/complete','POST',{'answers':answers},expected=(409,))
        mark('real quiz grading, next recommendation and duplicate first-attempt protection')
        old=call('sessions','POST',{'node_slug':'lg/vector'})['data']['id']
        call('profile','DELETE')
        call('sessions/'+old+'/complete','POST',{'answers':{'distance':0,'ann':1,'tradeoff':0}},expected=(404,409))
        assert call('evidence')['total']==0
        assert call('profile')['summary']['mastered']==0
        mark('clear blocks old session resurrection')
        # Synchronized real requests exercise database serialization; final clear
        # invalidates every launched session even if a completion won the race.
        for i in range(5):
            old=call('sessions','POST',{'node_slug':'lg/basics'})['data']['id']
            with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
                fs=[pool.submit(call,'sessions/'+old+'/complete','POST',{'answers':answers},ta,(200,404,409)),pool.submit(call,'profile','DELETE')]
                for f in fs:f.result()
            assert call('evidence')['total']==0
        mark('5 real HTTP completion/clear races leave zero evidence')
        (out/'result.json').write_text(json.dumps(dict(status='passed',tests=tests,requests=records,kb=kb),indent=2))
    except Exception as e:
        (out/'result.json').write_text(json.dumps(dict(status='failed',tests=tests,requests=records,error=str(e)),indent=2))
        raise
    finally: print('Artifacts:',out)

if __name__=='__main__':main()
