#!/usr/bin/env python3
"""Live permission revocation on the actually uploaded Hello Algo KB; no invitations."""
import importlib.util
import json
from pathlib import Path
import secrets
import urllib.request
import urllib.error
import uuid

ROOT=Path(__file__).resolve().parents[1]
def module(name,file):
    spec=importlib.util.spec_from_file_location(name,ROOT/'scripts'/file)
    result=importlib.util.module_from_spec(spec);spec.loader.exec_module(result);return result

def main():
    p=module('practice','learning-graph-hello-practice.py')
    live=module('live','learning-graph-live-check.py')
    records=[]
    def req(path,method='GET',data=None,token=None,expected=(200,201)):
        h={'Content-Type':'application/json'}
        if token:h['Authorization']='Bearer '+token
        r=urllib.request.Request('http://127.0.0.1:18084/api/v1/'+path,method=method,headers=h,data=json.dumps(data).encode() if data is not None else None)
        try:
            with urllib.request.urlopen(r,timeout=30) as response:status=response.status;body=json.load(response)
        except urllib.error.HTTPError as e:status=e.code;body=json.load(e)
        records.append({'path':path,'method':method,'status':status})
        assert status in expected,(path,status)
        return body
    owner=json.loads((p.OUT/'private-auth.json').read_text())
    suffix=uuid.uuid4().hex[:10];credentials={'username':'hello_viewer_'+suffix,'email':suffix+'@example.test','password':secrets.token_urlsafe(24)}
    req('auth/register','POST',credentials)
    viewer=req('auth/login','POST',{'email':credentials['email'],'password':credentials['password']})
    (p.OUT/'private-viewer.json').write_text(json.dumps(viewer))
    tenant=owner['active_tenant']['id'];other=viewer['active_tenant']['id'];uid=owner['user']['id'];vid=viewer['user']['id'];token=viewer['token']
    base=f'knowledgebase/{p.KB}/learning/'
    org=str(uuid.uuid4());share=str(uuid.uuid4())
    req(base+'profile',token=token,expected=(403,404))
    live.sql(f"INSERT INTO organizations(id,name,owner_id,owner_tenant_id,invite_code,created_at,updated_at) VALUES ('{org}','Hello Algo disposable sharing','{uid}',{tenant},'{uuid.uuid4().hex}',NOW(),NOW());"
             f"INSERT INTO organization_tenant_members(id,organization_id,tenant_id,role,representative_user_id) VALUES ('{uuid.uuid4()}','{org}',{tenant},'admin','{uid}'),('{uuid.uuid4()}','{org}',{other},'viewer','{vid}');"
             f"INSERT INTO kb_shares(id,knowledge_base_id,organization_id,shared_by_user_id,source_tenant_id,permission,created_at,updated_at) VALUES ('{share}','{p.KB}','{org}','{uid}',{tenant},'viewer',NOW(),NOW());")
    try:
        req(base+'profile',token=token)
        session=req(base+'sessions','POST',{'node_slug':'concept/stack'},token)['data']['id']
        assert req(base+'export',token=token)['evidence']==[]
        # Wiki author API remains denied to a viewer even while the share is live.
        req(f'knowledgebase/{p.KB}/wiki/pages/concept/stack','PUT',{'page_metadata':{'learning':{'enabled':False}}},token,expected=(403,))
        live.sql(f"UPDATE kb_shares SET deleted_at=NOW() WHERE id='{share}';")
        for endpoint in ['profile','evidence','recommendations','export']:
            req(base+endpoint,token=token,expected=(403,404))
        req(base+'sessions/'+session+'/complete','POST',{'answers':{'peek':0,'pop':1,'size':0,'next':0}},token,expected=(403,404))
        req(base+'profile','DELETE',token=token,expected=(403,404))
        report={'status':'passed','kb':p.KB,'scope':'actual uploaded textbook; direct local share fixture, no message or invitation','requests':records}
        (p.OUT/'permissions.json').write_text(json.dumps(report,indent=2))
        print('PASS: actual textbook cross-tenant access, author denial and revocation (read/export/late answer/clear).')
    finally:
        live.sql(f"UPDATE kb_shares SET deleted_at=COALESCE(deleted_at,NOW()) WHERE id='{share}';")

if __name__=='__main__':main()
