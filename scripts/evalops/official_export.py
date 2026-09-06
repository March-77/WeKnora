#!/usr/bin/env python3
"""Export labeled native-protocol inputs without inventing missing predictions.

Scores are not generated here. Feed these files to the cited official scorer
only after actually running the corresponding official input protocol.
"""
import argparse
import json
from pathlib import Path

from datasets import canonical, rows, digest
from suite import read


def export(bundle, predictions, output):
    lock = read(bundle / "dataset.lock.json")
    cases = list(rows(bundle / "dataset.jsonl"))
    for name in ['dataset.jsonl', 'fixtures.jsonl']:
        if digest((bundle / name).read_bytes()) != lock['sha256'][name]:
            raise ValueError('prepared bundle integrity check failed')
    prediction_rows = list(rows(predictions))
    predicted = {x["case_key"]: x for x in prediction_rows}
    if len(predicted) != len(prediction_rows):
        raise ValueError('duplicate prediction case IDs')
    if set(predicted) != {x["case_key"] for x in cases}:
        raise ValueError("predictions must cover exactly the locked case IDs")
    output.mkdir(parents=True, exist_ok=False)
    kind = lock["source_lock"]["adapter"]
    if kind == "retrieval":
        qrels, trec_qrels, ranking = ["query-id\tcorpus-id\tscore"], [], []
        for c in cases:
            pred = predicted[c["case_key"]]
            if pred.get("retrieved_passage_ids") is None:
                raise ValueError("retrieved document IDs unavailable")
            for pid, score in c["metadata"]["qrels"].items():
                qrels.append(f"{c['case_key']}\t{pid}\t{score}")
                if int(score) != score:
                    raise ValueError('TREC relevance must be integer graded')
                trec_qrels.append(f"{c['case_key']} 0 {pid} {int(score)}")
            for rank, pid in enumerate(pred["retrieved_passage_ids"], 1):
                ranking.append(f"{c['case_key']} Q0 {pid} {rank} {1/rank} weknora")
        (output / "qrels.tsv").write_text("\n".join(qrels)+"\n", encoding="utf-8")
        (output / "qrels.trec").write_text("\n".join(trec_qrels)+"\n", encoding="utf-8")
        (output / "run.trec").write_text("\n".join(ranking)+"\n", encoding="utf-8")
    elif kind == "hotpot":
        # Supporting facts are predictions, not copied gold labels.
        if any("supporting_facts" not in x for x in predicted.values()):
            raise ValueError("Hotpot official export requires predicted supporting_facts; document recall is insufficient")
        result = {"answer": {k: v["answer"] for k, v in predicted.items()},
                  "sp": {k: v["supporting_facts"] for k, v in predicted.items()}}
        (output / "predictions.json").write_bytes(canonical(result))
    elif kind == "cmrc":
        (output / "predictions.json").write_bytes(canonical({k: v["answer"] for k, v in predicted.items()}))
    else:
        (output / "predictions.jsonl").write_bytes(b"".join(canonical({"id": c["case_key"], "query": c["question"],
            "ans": c["metadata"]["answer_groups"], "prediction": predicted[c["case_key"]]["answer"],
            "metadata": c["metadata"]}) for c in cases))
    (output / "protocol.json").write_bytes(canonical({"executed_protocol": lock["protocol"],
        "official_protocol": lock["official_protocol"], "official_score_claim": False,
        "warning": "Scorer-compatible export does not make an E2E/sampled run an official protocol run."}))
    (output / 'manifest.json').write_bytes(canonical({'input_predictions_sha256': digest(predictions.read_bytes()),
        'bundle_lock_sha256': digest((bundle / 'dataset.lock.json').read_bytes()),
        'files': {p.name: digest(p.read_bytes()) for p in sorted(output.iterdir()) if p.is_file()}}))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--bundle", type=Path, required=True)
    p.add_argument("--predictions", type=Path, required=True)
    p.add_argument("--output", type=Path, required=True)
    a = p.parse_args()
    export(a.bundle, a.predictions, a.output)
