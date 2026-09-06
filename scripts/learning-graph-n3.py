#!/usr/bin/env python3
"""Evaluate unmodified N3 RSS-500 mention labels, including publisher notInWiki."""
import argparse
import hashlib
import json
import sys
from collections import defaultdict, Counter
from pathlib import Path
from urllib.parse import unquote
sys.path.insert(0,str(Path(__file__).resolve().parents[1]/'.local/learning-graph/python-packages'))
from rdflib import Graph, Namespace

def convert(source, output):
    output.mkdir(parents=True,exist_ok=False)
    g=Graph().parse(source,format='turtle')
    nif=Namespace('http://persistence.uni-leipzig.org/nlp2rdf/ontologies/nif-core#')
    its=Namespace('http://www.w3.org/2005/11/its/rdf#')
    rows=[];labels=defaultdict(set)
    for subject,anchor in g.subject_objects(nif.anchorOf):
        target=str(g.value(subject,its.taIdentRef) or '')
        target=target.replace('http://dbpedia.org/page/','http://dbpedia.org/resource/')
        if not target: raise ValueError('Missing reference label')
        if not target.startswith(('http://dbpedia.org/resource/','http://aksw.org/notInWiki/')):
            raise ValueError('Unknown label namespace: '+target)
        key=''.join(c.lower() for c in str(anchor) if c.isalnum())
        rows.append(dict(id=str(subject),anchor=str(anchor),target=target,key=key,context=str(g.value(subject,nif.referenceContext))))
        labels[key].add(target)
    # Vocabulary is the union of publisher-linked DBpedia titles. This gives
    # optimistic closed-vocabulary coverage, not full Wikipedia retrieval.
    targets=sorted({r['target'] for r in rows if 'dbpedia.org/resource/' in r['target']})
    nodes=[dict(Slug=t,Title=unquote(t.split('/resource/')[1]).replace('_',' '),PageType='entity') for t in targets]
    base=dict(status='public_observed',source='https://github.com/AKSW/n3-collection/blob/master/RSS-500.ttl',
              license='CC-BY-NC-SA-4.0',label_origin='Original N3 RSS-500 itsrdf:taIdentRef; notInWiki means reject. No local adjudication.',
              protocol='benchmarks/learning-graph/study/PUBLIC_PROTOCOL.md#n3-rss-500-v1')
    splits={s:dict(base,split=s,cases=[]) for s in ('development','test')}
    # Union documents connected by a repeated normalized mention. Neither
    # duplicated query strings nor mentions from the same source sentence can
    # cross development/test. Bootstrap uses these same components.
    parent={r['context']:r['context'] for r in rows}
    def find(x):
        while parent[x]!=x: parent[x]=parent[parent[x]];x=parent[x]
        return x
    first={}
    for r in rows:
        if r['key'] in first:
            a,b=find(r['context']),find(first[r['key']]);parent[max(a,b)]=min(a,b)
        else:first[r['key']]=r['context']
    for r in sorted(rows,key=lambda r:r['id']):
        cluster=hashlib.sha256(find(r['context']).encode()).hexdigest()
        split='development' if int(cluster[:8],16)%5==0 else 'test'
        nil='notInWiki/' in r['target']
        stratum='publisher_nil' if nil else ('ambiguous_surface' if len(labels[r['key']])>1 else 'linked')
        splits[split]['cases'].append(dict(id=r['id'],group=cluster[:16],kind='mapping',stratum=stratum,
            reference=r['id'],mapping_input=dict(Text=r['anchor']),mapping_nodes=nodes,mapping_label='' if nil else r['target']))
    manifest=dict(source_sha256=hashlib.sha256(source.read_bytes()).hexdigest(),catalog=len(nodes),
                  contexts=len(parent),components=len({find(k) for k in parent}),raw_mentions=len(rows))
    for split,payload in splits.items():
        dest=output/(split+'.json');dest.write_text(json.dumps(payload,ensure_ascii=False,separators=(',',':')),encoding='utf-8')
        manifest[split]=dict(cases=len(payload['cases']),strata=dict(Counter(c['stratum'] for c in payload['cases'])),
            clusters=len({c['group'] for c in payload['cases']}),sha256=hashlib.sha256(dest.read_bytes()).hexdigest())
    (output/'manifest.json').write_text(json.dumps(manifest,indent=2),encoding='utf-8');print(json.dumps(manifest,indent=2))

if __name__=='__main__':
    p=argparse.ArgumentParser(description=__doc__);p.add_argument('--source',type=Path,required=True);p.add_argument('--output',type=Path,required=True)
    a=p.parse_args();convert(a.source,a.output)
