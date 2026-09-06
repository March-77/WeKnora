#!/usr/bin/env python3
"""Actual textbook Wiki edits and original-document deletion boundary checks."""
import importlib.util
import json
from pathlib import Path
import time
import urllib.error
from datetime import datetime, timezone
ROOT=Path(__file__).resolve().parents[1]
def main():
    spec=importlib.util.spec_from_file_location('practice',ROOT/'scripts/learning-graph-hello-practice.py')
    p=importlib.util.module_from_spec(spec);spec.loader.exec_module(p)
    c=p.configure(lambda ap: ap.add_argument('--phase',choices=['prepare','after-browser-delete'],required=True))
    base=f'knowledgebase/{p.KB}/learning/'
    pagepath=f'knowledgebase/{p.KB}/wiki/pages/{c.array_slug}'
    def save(n,x): (p.OUT/n).write_text(json.dumps(x,ensure_ascii=False,indent=2),encoding='utf-8')
    def start(): return p.request(base+'sessions','POST',{'node_slug':c.array_slug})['data']['id']
    answers={'index':0,'insert':0,'find':1,'extend':0}
    def complete(s): return p.request(base+f'sessions/{s}/complete','POST',{'answers':answers})
    def reject(s):
        try: complete(s)
        except urllib.error.HTTPError as e:
            assert e.code in (404,409), e.code
            return e.code
        raise AssertionError('Stale session accepted')
    if c.phase=='prepare':
        report={'started_at':datetime.now(timezone.utc).isoformat(),'classification':'formative lifecycle acceptance'}
        original=p.request(pagepath);save('array-before-edit.json',original)
        # Use a declared new formative instrument revision: cleared first-attempt
        # fingerprints stay tombstoned and must not be silently restored.
        meta=original['page_metadata']
        meta['learning']['quiz']['version']='hello-algo-lifecycle-v1'
        original=p.request(pagepath,'PUT',{'version':original['version'],'page_metadata':meta})
        session=start()
        # A harmless content clarification must preserve the immutable answer key.
        updated=p.request(pagepath,'PUT',{'version':original['version'],'content':original['content']+'\n\n> 复演说明：本页来自《Hello 算法》数组小节；练习仅用于形成性流程验收。\n'})
        result=complete(session);save('content-edit-completion.json',result)
        assert result['data']['state']['status']=='mastered'
        report['content_edit_snapshot']='passed: original source remains valid and snapshot answers retained'
        old=start()
        p.request(pagepath,'PUT',{'version':updated['version'],'source_refs':[]})
        revoked=p.request(base+'export');save('source-removed-export.json',revoked)
        state=next(s for s in revoked['states'] if s['node_slug']==c.array_slug)
        assert state['status']!='mastered' and state['confidence']==0,state
        report['removed_source_late_status']=reject(old)
        assert len(revoked['evidence'])==4,'Historical answers must remain auditable'
        current=p.request(pagepath)
        p.request(pagepath,'PUT',{'version':current['version'],'source_refs':original['source_refs']})
        indexpath=f'knowledgebase/{p.KB}/wiki/pages/index'
        idx=p.request(indexpath);save('index-before-correction.json',idx)
        content=idx['content'].replace('链表、数组、栈与队列四种基础线性数据结构','数组、链表、栈三种基础线性数据结构')
        if content!=idx['content']:
            fixed=p.request(indexpath,'PUT',{'version':idx['version'],'content':content})
            save('index-after-correction.json',fixed)
            report['model_index_scope_correction']='Removed unsupported claim of a fourth uploaded queue section; mentions in source context retained'
        doc=next(d for d in p.request(f'knowledge-bases/{p.KB}/knowledge')['data'] if d['file_name']=='array.md')
        report['delete_document_id']=doc['id'];report['old_session']=start();report['status']='prepared'
        save('lifecycle-result.json',report)
        print('PASS content snapshot and source removal. Delete array.md in browser, then run --phase after-browser-delete.')
    else:
        report=json.loads((p.OUT/'lifecycle-result.json').read_text(encoding='utf-8'))
        for _ in range(60):
            docs=p.request(f'knowledge-bases/{p.KB}/knowledge')['data']
            if not any(d['id']==report['delete_document_id'] for d in docs): break
            time.sleep(1)
        else: raise AssertionError('Original array.md still exists')
        report['deleted_source_late_status']=reject(report['old_session'])
        export=p.request(base+'export');save('deleted-document-export.json',export)
        states=[s for s in export['states'] if s['node_slug']==c.array_slug]
        assert all(s['status']!='mastered' and s['confidence']==0 for s in states),states
        report['status']='passed';report['finished_at']=datetime.now(timezone.utc).isoformat()
        save('lifecycle-result.json',report)
        print('PASS original document deleted, mastery removed, old session rejected.')
if __name__=='__main__':main()
