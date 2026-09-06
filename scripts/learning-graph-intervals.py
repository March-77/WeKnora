#!/usr/bin/env python3
"""Paired cluster-bootstrap intervals from a study report, without model calls."""
import argparse
import json
import random
from collections import defaultdict
from pathlib import Path

def estimate(rows, metric):
    if metric in ('precision', 'recall'):
        denominator = sum(r['metrics']['accepted' if metric == 'precision' else 'mappable'] for r in rows)
        return sum(r['metrics']['correct_accepted'] for r in rows) / denominator if denominator else None
    return sum(r['metrics'][metric] for r in rows) / len(rows) if rows else None

def intervals(report, draws=2000, seed=20260906):
    rng = random.Random(seed)
    result = []
    comparisons = [('mapping', 'title_exact', ['precision', 'recall', 'correct']),
                   *[('mastery', b, ['brier']) for b in ('prior','read_count','training_rate','empirical_beta')],
                   *[('recommendation', b, ['ndcg_at_5','recall_at_5','mrr']) for b in ('degree','training_popularity')]]
    for kind, baseline, metrics in comparisons:
        if not any(r['kind'] == kind and r['method'] == baseline for r in report['cases']): continue
        groups = defaultdict(list)
        for row in report['cases']:
            if row['kind'] == kind and row['method'] in ('production', baseline):
                groups[row['group']].append(row)
        names = sorted(groups)
        for metric in metrics:
            values = []
            if len(names) >= 2:
                for _ in range(draws):
                    sample = [row for group in rng.choices(names, k=len(names)) for row in groups[group]]
                    a = estimate([row for row in sample if row['method'] == 'production'], metric)
                    b = estimate([row for row in sample if row['method'] == baseline], metric)
                    if a is not None and b is not None:
                        values.append(a-b)
            values.sort()
            result.append({'kind': kind, 'metric': metric, 'baseline': baseline, 'clusters': len(names),
                           'delta': 'production minus baseline; lower is better for brier', 'valid_draws': len(values),
                           'ci95': [values[int(.025*(len(values)-1))], values[int(.975*(len(values)-1))]] if values else None})
    return {'seed': seed, 'draws': draws, 'method': 'paired percentile bootstrap by anonymous learner/course cluster',
            'evidence_class': report['evidence_class'], 'dataset_sha256': report['dataset_sha256'], 'intervals': result,
            'limitations': 'Descriptive offline intervals; small samples and multiple comparisons preclude broad or causal claims.'}

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('report', type=Path)
    parser.add_argument('--output', required=True, type=Path)
    args = parser.parse_args()
    report = json.loads(args.report.read_text(encoding='utf-8'))
    with args.output.open('x', encoding='utf-8') as handle:
        json.dump(intervals(report), handle, ensure_ascii=False, indent=2)
        handle.write('\n')

if __name__ == '__main__':
    main()
