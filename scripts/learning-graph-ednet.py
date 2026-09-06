#!/usr/bin/env python3
"""Adapt genuine EdNet KT1 records; no generated labels, models or probabilities.

Requires the publisher's KT1 ZIP and contents/questions.csv. Writes frozen
development/test inputs, provenance, selection audit and per-case references.
"""
import argparse
import csv
import hashlib
import io
import json
from collections import Counter, defaultdict
from datetime import datetime, timezone
from pathlib import Path
from zipfile import ZipFile

SEED = 'learning-graph-ednet-v1-20260906'

def digest(value):
    return hashlib.sha256((SEED + value).encode()).hexdigest()

def file_hash(path):
    h = hashlib.sha256()
    with path.open('rb') as f:
        for b in iter(lambda: f.read(1024 * 1024), b''): h.update(b)
    return h.hexdigest()

def stamp(ms):
    return datetime.fromtimestamp(ms / 1000, timezone.utc).isoformat().replace('+00:00', 'Z')

def heldout(bundle):
    return int(digest('bundle:' + bundle)[:8], 16) % 5 == 0

def select_records(rows, questions, counts):
    result, seen = [], set()
    for r in sorted(rows, key=lambda r: (int(r['timestamp']), int(r['solving_id']), r['question_id'])):
        counts['raw_rows'] += 1
        q = questions.get(r['question_id'])
        if q is None or ';' in q['tags'] or q['tags'] in ('', '-1'):
            counts['excluded_non_single_skill'] += 1; continue
        if r['user_answer'] not in 'abcd' or not r['user_answer']:
            counts['invalid_answer'] += 1; continue
        if r['question_id'] in seen:
            counts['repeated_item'] += 1; continue
        seen.add(r['question_id'])
        # timestamp is presentation time; evidence is available only after
        # the recorded elapsed time. Both are publisher-shifted real times.
        result.append(dict(item=r['question_id'], bundle=q['bundle_id'], skill='skill/' + q['tags'],
                           start=int(r['timestamp']), end=int(r['timestamp']) + max(0, int(r['elapsed_time'])),
                           correct=int(r['user_answer'] == q['correct_answer']), part=q['part']))
    counts['eligible_first_single_skill'] += len(result)
    return result

def point(r):
    return dict(EvidenceType='quiz_answer', Direction='positive' if r['correct'] else 'negative',
                Weight=1.2, HalfLifeDays=120, OccurredAt=stamp(r['end']))

def baseline_statistics(training, cutoff, learner):
    rates, popularity = defaultdict(lambda: [0, 0]), Counter()
    for owner, r in training:
        if owner == learner or r['end'] >= cutoff:
            continue
        rates[r['skill']][0] += r['correct']; rates[r['skill']][1] += 1
        popularity[r['skill']] += 1
    global_rate = (1 + sum(v[0] for v in rates.values())) / (2 + sum(v[1] for v in rates.values()))
    return rates, popularity, global_rate

def convert(archive, questions_path, out, learners=1000):
    out.mkdir(parents=True, exist_ok=False)
    questions = {r['question_id']: r for r in csv.DictReader(questions_path.open(encoding='utf-8'))}
    catalog = sorted({'skill/' + q['tags'] for q in questions.values() if ';' not in q['tags'] and q['tags'] not in ('', '-1')})
    audits, data = {}, {}
    with ZipFile(archive) as z:
        selected = sorted((n for n in z.namelist() if n.startswith('KT1/') and n.endswith('.csv')), key=digest)[:learners]
        # First 20% of the hash-selected learners are development. IDs cannot
        # occur in both splits. No outcome or sequence-length based sampling.
        for i, name in enumerate(selected):
            counts = Counter()
            rows = list(csv.DictReader(io.StringIO(z.read(name).decode('utf-8'))))
            records = select_records(rows, questions, counts)
            split = 'development' if i < learners // 5 else 'test'
            data[name] = (split, records)
            audits[name] = dict(split=split, **counts)
    training = [(name, r) for name, (split, records) in data.items() if split == 'development'
                for r in records if not heldout(r['bundle'])]
    outputs = {s: dict(status='public_observed', source='https://github.com/riiid/ednet', license='CC-BY-NC-4.0',
                      label_origin='Publisher answer keys joined with actual KT1 first responses; no local annotators.',
                      protocol='benchmarks/learning-graph/study/PUBLIC_PROTOCOL.md#ednet-v1', split=s, cases=[])
               for s in ('development', 'test')}
    for name, (split, records) in data.items():
        if len(records) < 5:
            audits[name]['no_case'] = 'fewer_than_5_eligible_first_attempts'; continue
        cutoff = records[int(.7 * (len(records)-1))]['start']
        rates, popularity, global_rate = baseline_statistics(training, cutoff, name)
        history = [r for r in records if r['end'] < cutoff and not heldout(r['bundle'])]
        future = [r for r in records if r['start'] > cutoff and heldout(r['bundle'])]
        histories = defaultdict(list)
        for r in history: histories[r['skill']].append(r)
        taken = set()
        for r in future:
            if r['skill'] in taken: continue
            taken.add(r['skill'])
            past = histories[r['skill']]
            rate = rates.get(r['skill'], [0, 0])
            outputs[split]['cases'].append(dict(id=digest(name)[:16] + ':' + r['item'], group=digest(name)[:16],
                kind='mastery', stratum=('history' if past else 'cold') + '/part' + r['part'],
                reference=name + '#' + r['item'], outcome_item=r['item'], history_items=[x['item'] for x in past],
                as_of=stamp(cutoff), outcome_at=stamp(r['end']), outcome=r['correct'], evidence=[point(x) for x in past],
                base_rate=(1+rate[0])/(2+rate[1]) if rate[1] else global_rate))
            if len(taken) == 10: break
        # One actual next held-out interaction per learner. No made-up
        # prerequisite graph, titles, interests, or expert relevance labels.
        if future:
            target = future[0]
            candidates = [dict(NodeSlug=slug, Title=slug, PageType='concept', Branch='ednet', LinkCount=0,
                               Difficulty=3, Interest=.55, Novelty=max(.2, 1/(1+.2*len(histories[slug])))) for slug in catalog]
            outputs[split]['cases'].append(dict(id=digest(name)[:16]+':next', group=digest(name)[:16],
                kind='recommendation', stratum='next_heldout_single_skill', reference=name+'#'+target['item'],
                outcome_item=target['item'], history_items=[r['item'] for r in history], as_of=stamp(cutoff),
                candidates=candidates, histories={k:[point(r) for r in v] for k,v in histories.items()},
                relevant=[target['skill']], popularity=dict(popularity)))
        audits[name].update(history=len(history), future=len(future), cutoff=stamp(cutoff), mastery_cases=len(taken))
    provenance = dict(seed=SEED, learners=learners, catalog_size=len(catalog),
                      raw_sha256=file_hash(archive), questions_sha256=file_hash(questions_path),
                      raw_archive=str(archive), questions=str(questions_path),
                      baseline_policy='Development non-heldout bundles completed strictly before each case cutoff; exclude current development learner.',
                      learners_audit=audits)
    for split, payload in outputs.items():
        path=out/(split+'.json'); path.write_text(json.dumps(payload, separators=(',', ':')), encoding='utf-8')
        provenance[split] = dict(cases=len(payload['cases']), sha256=file_hash(path),
                                kinds=dict(Counter(c['kind'] for c in payload['cases'])))
    (out/'manifest.json').write_text(json.dumps(provenance, indent=2), encoding='utf-8')
    print(json.dumps({s:provenance[s] for s in outputs}, indent=2))

if __name__ == '__main__':
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('--archive', required=True, type=Path); p.add_argument('--questions', required=True, type=Path)
    p.add_argument('--output', required=True, type=Path); p.add_argument('--learners',type=int,default=1000)
    a=p.parse_args(); convert(a.archive,a.questions,a.output,a.learners)
