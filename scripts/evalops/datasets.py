"""Pinned public benchmark ingestion. No network activity on import.

JSONL is the durable interchange format. Native labels stay in metadata so a
retrieval claim is never silently turned into a fabricated answer reference.
"""
from __future__ import annotations

import csv
import hashlib
import json
import os
from pathlib import Path
import urllib.request


def digest(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def canonical(value) -> bytes:
    return (json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":")) + "\n").encode()


def sample(records, limit: int, seed: int, key=lambda x: x["case_key"]):
    """Order-independent hash ranking; full mode uses the identical ordering."""
    ordered = sorted(records, key=lambda x: (digest(f"{seed}\0{key(x)}".encode()), str(key(x))))
    return ordered[:limit] if limit else ordered


def fetch_file(spec, root: Path, allow_download=False) -> Path:
    target = root / spec["local"]
    if not target.resolve().is_relative_to(root.resolve()):
        raise ValueError("source path escapes cache")
    if not target.exists():
        if not allow_download:
            raise ValueError(f"missing {target}; downloading requires --download")
        target.parent.mkdir(parents=True, exist_ok=True)
        temporary = target.with_suffix(target.suffix + ".partial")
        try:
            with urllib.request.urlopen(spec["url"], timeout=120) as response, temporary.open("wb") as out:
                count = 0
                while block := response.read(1 << 20):
                    count += len(block)
                    if count > spec["size"]:
                        raise ValueError("download exceeds locked size")
                    out.write(block)
            verify(temporary, spec)
            os.replace(temporary, target)
        finally:
            temporary.unlink(missing_ok=True)
    verify(target, spec)
    return target


def verify(path, spec):
    size = path.stat().st_size
    if size != spec["size"]:
        raise ValueError(f"size mismatch: {path}")
    sha = hashlib.sha256()
    git = hashlib.sha1(f"blob {size}\0".encode())
    with path.open("rb") as stream:
        while block := stream.read(1 << 20):
            sha.update(block)
            git.update(block)
    algorithm = "sha256" if "sha256" in spec else "git_blob_sha1"
    actual = sha.hexdigest() if algorithm == "sha256" else git.hexdigest()
    if actual != spec[algorithm]:
        raise ValueError(f"{algorithm} mismatch: {path}")
    return sha.hexdigest()


def rows(path):
    if path.suffix == ".parquet":
        import pyarrow.parquet as pq
        for batch in pq.ParquetFile(path).iter_batches(batch_size=1024):
            yield from batch.to_pylist()
    elif path.suffix == ".tsv":
        with path.open(encoding="utf-8") as stream:
            yield from csv.DictReader(stream, delimiter="\t")
    else:
        with path.open(encoding="utf-8") as stream:
            for line in stream:
                if line.strip():
                    yield json.loads(line)


def fixture(key, content, **metadata):
    if not str(content).strip():
        raise ValueError(f"empty passage {key}")
    return {"id": str(key), "content": content, "metadata": metadata}


def case(key, question, refs, answers, language, **metadata):
    return {"case_key": str(key), "question": question,
            "expected_answer": answers[0] if answers else "",
            "relevant_passage_ids": list(dict.fromkeys(refs)),
            "metadata": {"language": language, "answers": answers, **metadata}}


def retrieval(corpus, queries, qrels, language):
    docs = {str(r.get("id", r.get("_id"))): fixture(r.get("id", r.get("_id")),
            (r.get("title", "") + "\n" + r["text"]).strip(), source_id=str(r.get("id", r.get("_id")))) for r in corpus}
    relevance = {}
    for r in qrels:
        q, p = str(r.get("qid", r.get("query-id"))), str(r.get("pid", r.get("corpus-id")))
        if float(r["score"]) > 0:
            if p not in docs:
                raise ValueError(f"qrel {q} references absent corpus id {p}")
            relevance.setdefault(q, {})[p] = float(r["score"])
    cases = []
    for q in queries:
        key = str(q.get("id", q.get("_id")))
        if key in relevance:
            cases.append(case(key, q["text"], sorted(relevance[key]), [], language,
                              task="retrieval", qrels=relevance[key], answer_quality_available=False))
    if {c["case_key"] for c in cases} != set(relevance):
        raise ValueError("qrels contain missing queries")
    return cases, docs


def cmrc(data, strict=True):
    cases, docs = [], {}
    for article in data["data"]:
        for paragraph in article["paragraphs"]:
            content = paragraph["context"]
            key = "cmrc:" + digest(content.encode())
            docs[key] = fixture(key, content, source_id=paragraph.get("id"), title=article.get("title", ""))
            for q in paragraph["qas"]:
                answers = q["answers"]
                if not answers:
                    raise ValueError("CMRC requires public labeled dev data")
                issues = []
                for a in answers:
                    start = a["answer_start"]
                    if content[start:start + len(a["text"])] != a["text"]:
                        issues.append("CMRC answer span mismatch")
                        if strict:
                            raise ValueError(f"CMRC answer span mismatch: {q['id']}")
                cases.append(case(q["id"], q["question"], [key], list(dict.fromkeys(a["text"] for a in answers)),
                                  "zh", task="qa", answer_spans=answers, source_split="dev"))
                if issues:
                    cases[-1]["metadata"]["source_annotation_issues"] = issues
    return cases, docs


def pairs(value, a, b):
    return list(zip(value[a], value[b])) if isinstance(value, dict) else [(x[a], x[b]) if isinstance(x, dict) else tuple(x) for x in value]


def hotpot(records, strict=True):
    cases, docs = [], {}
    for r in records:
        key = str(r.get("id", r.get("_id")))
        title_ids, sentence_ids = {}, {}
        for title, sentences in pairs(r["context"], "title", "sentences"):
            content = title + "\n" + "".join(sentences)
            pid = "hotpot:" + digest(content.encode())
            docs[pid] = fixture(pid, content, title=title, sentences=sentences)
            title_ids[title] = pid
            sentence_ids[title] = sentences
        support = pairs(r["supporting_facts"], "title", "sent_id")
        issues = []
        for title, index in support:
            if title not in title_ids or not 0 <= index < len(sentence_ids[title]):
                issues.append(f"Hotpot supporting fact missing: {title}/{index}")
                if strict:
                    raise ValueError(f"Hotpot supporting fact missing: {key}/{title}/{index}")
        cases.append(case(key, r["question"], [title_ids[t] for t, _ in support if t in title_ids], [r["answer"]], "en",
                          task="qa", supporting_facts=support, context_ids=list(title_ids.values()),
                          type=r["type"], level=r["level"], source_split="distractor/validation"))
        if issues:
            cases[-1]["metadata"]["source_annotation_issues"] = issues
    return cases, docs


def rgb(records, language, variant):
    """Preserve AND-of-OR answer groups and all counterfactual labels."""
    cases, docs = [], {}
    for r in records:
        refs, groups, context_ids = [], [], []
        positive = r["positive"]
        if variant != "integration":
            positive = [positive]
        for group in positive:
            group_ids = []
            for text in group:
                pid = f"rgb:{language}:" + digest(text.encode())
                docs[pid] = fixture(pid, text)
                group_ids.append(pid)
                refs.append(pid)
            groups.append(group_ids)
        context_ids.extend(refs)
        wrong, negative = [], []
        for kind, target in [("negative", negative), ("positive_wrong", wrong)]:
            for text in r.get(kind, []):
                pid = f"rgb:{language}:" + digest(text.encode())
                docs[pid] = fixture(pid, text)
                target.append(pid)
                context_ids.append(pid)
        answer = r["answer"]
        answer_groups = answer if isinstance(answer, list) else [answer]
        # RGB outer lists are conjunctions, inner lists are aliases.
        display = "; ".join(x[0] if isinstance(x, list) else x for x in answer_groups)
        cases.append(case(f"{variant}:{r['id']}", r["query"], refs, [display], language,
                          task="robustness", variant=variant, answer_groups=answer_groups,
                          evidence_groups=groups, negative_ids=negative, counterfactual_ids=wrong,
                          fake_answer=r.get("fakeanswer"), context_ids=context_ids))
    return cases, docs


def rgb_scenarios(cases, seed):
    """Deterministic five-passage perturbations with isolated per-case corpora.

    These are labeled E2E adaptations. The upstream scripts use different RNG
    sequencing and therefore are not claimed as official RGB protocol runs.
    """
    import copy
    result = []
    for original in cases:
        meta = original["metadata"]
        rates = [0, .2, .4, .6, .8, 1] if meta["variant"] == "noise" else [0]
        for rate in rates:
            item = copy.deepcopy(original)
            m = item["metadata"]
            positives = item["relevant_passage_ids"]
            if m["variant"] == "counterfactual":
                contexts = m["counterfactual_ids"][:3] + m["negative_ids"][:2]
            elif m["variant"] == "integration":
                contexts = [group[0] for group in m["evidence_groups"] if group]
                contexts += m["negative_ids"][:max(0, 5-len(contexts))]
            else:
                negatives = int(5*rate)
                contexts = positives[:5-negatives] + m["negative_ids"][:negatives]
            contexts = sorted(set(contexts), key=lambda x: digest(f"{seed}\0{item['case_key']}\0{x}".encode()))
            if not contexts:
                raise ValueError(f"empty RGB scenario: {item['case_key']}")
            m.update(context_ids=contexts, noise_rate=rate, passage_count=len(contexts),
                     expected_refusal=(rate == 1), scenario_protocol="rgb-five-passage-e2e-v1")
            item["case_key"] += f":noise={rate:g}"
            if rate == 1:
                m["answers"] = ["信息不足", "insufficient information"]
                item["expected_answer"] = m["answers"][0 if m["language"] == "zh" else 1]
            result.append(item)
    return result


def prepare(entry, cache, output, limit, seed, distractors, download=False, accept_unlicensed=False,
            source_issue_policy="reject"):
    if source_issue_policy not in ("reject", "retain-e2e-v2"):
        raise ValueError("unknown source issue policy")
    if entry["license"]["status"] == "unverified" and not accept_unlicensed:
        raise ValueError("upstream license unspecified; review sources and explicitly use --accept-unverified-license")
    paths = {f["role"]: fetch_file(f, cache, download) for f in entry["files"]}
    kind = entry["adapter"]
    if kind == "retrieval":
        cases, docs = retrieval(rows(paths["corpus"]), rows(paths["queries"]), rows(paths["qrels"]), entry["language"])
    elif kind == "cmrc":
        cases, docs = cmrc(json.loads(paths["data"].read_text(encoding="utf-8")), strict=False)
    elif kind == "hotpot":
        cases, docs = hotpot(rows(paths["data"]), strict=False)
    else:
        cases, docs = rgb(rows(paths["data"]), entry["language"], entry["variant"])
    if len({c["case_key"] for c in cases}) != len(cases) or not cases:
        raise ValueError("duplicate case keys or empty labeled split")
    source_issues = [{"case_key": c["case_key"], "issues": c["metadata"]["source_annotation_issues"]}
                     for c in cases if c["metadata"].get("source_annotation_issues")]
    cases = sample(cases, limit, seed)
    invalid_selected = [c["case_key"] for c in cases if c["metadata"].get("source_annotation_issues")]
    if invalid_selected and source_issue_policy == "reject":
        raise ValueError(f"selected cases have invalid source evidence (no replacement or label repair): {invalid_selected}")
    if kind == "rgb":
        cases = rgb_scenarios(cases, seed)
    # Quick corpus contains all positive evidence AND deterministic distractors.
    # QA/RGB retains supplied negative contexts for each sampled question.
    if limit:
        selected = {p for c in cases for p in c["relevant_passage_ids"] + c["metadata"].get("context_ids", [])}
        selected.update(d["id"] for d in sample(list(docs.values()), distractors, seed, lambda d: d["id"]))
        docs = {p: docs[p] for p in sorted(selected)}
    output.mkdir(parents=True, exist_ok=True)
    for name, records in [("dataset.jsonl", cases), ("fixtures.jsonl", [docs[k] for k in sorted(docs)])]:
        (output / name).write_bytes(b"".join(canonical(r) for r in records))
    manifest = {"version": 1, "dataset": entry["id"], "language": entry["language"],
                "protocol": "weknora-case-corpus-e2e-v1" if kind == "rgb" else "weknora-pooled-corpus-e2e-v1", "official_protocol": entry["official_protocol"],
                "sampling": {"algorithm": "sha256(seed+NUL+case_key)", "seed": seed, "limit": limit,
                             "distractors": distractors, "selected_ids": [c["case_key"] for c in cases]},
                "cases": len(cases), "corpus": len(docs), "license": entry["license"],
                "source_annotation_issues": source_issues, "selected_evidence_validated": True,
                "source_lock": entry, "source_sha256": {role: digest(p.read_bytes()) for role, p in paths.items()},
                "sha256": {name: digest((output / name).read_bytes()) for name in ["dataset.jsonl", "fixtures.jsonl"]}}
    if source_issue_policy == "retain-e2e-v2":
        manifest.update(source_issue_policy=source_issue_policy,
                        protocol=manifest["protocol"].replace("-v1", "-source-issues-v2"),
                        selected_evidence_validated=not bool(invalid_selected),
                        selected_source_issue_ids=invalid_selected,
                        source_labels_modified=False,
                        official_span_sentence_joint_metrics="not_evaluated")
    (output / "dataset.lock.json").write_bytes(canonical(manifest))
    return manifest
