# Public evidence protocol, frozen before execution

## EdNet v1

Source: Choi et al., EdNet, https://github.com/riiid/ednet . Publisher license:
CC BY-NC 4.0 for research. KT1 release and contents ZIP linked by publisher;
archive SHA256, exact sampling and converted dataset hashes in manifest.json.

Seed learning-graph-ednet-v1-20260906. Select 1,000 learner files by SHA256
ordering, independent of outcomes and activity. First 200 development, remaining
800 test; no tuning of production v2. Global bundle hash bucket 0 mod 5 reserved
for outcomes, all other bundles for historical evidence/training baselines.
Thus neither repeated questions nor common-passage bundle items leak into
prediction history. First attempt per learner/item only. Restrict to questions
with one publisher expert skill tag; never invent semantic titles for opaque
tags. Report excluded multiple-skill records and inactive/short learners.

Per learner cutoff at the 70th percentile of eligible first presentations.
Evidence uses presentation timestamp plus recorded elapsed time, strictly before
cutoff; outcome presentations strictly after it. Publisher-shifted times retain
relative intervals; they are not represented as original calendar dates.
Mastery: first future held-out item per skill, max 10 skills per learner,
including cold skills. Call production CalculateMastery on actual correct/wrong
first responses, fixed production quiz weight 1.2 and half-life 120 days.
Baselines: 0.5 prior, development-only skill success rate with Beta(1,1)
smoothing/global fallback, and per-person unweighted nondecaying Beta(1,1).
Read-count baseline remains present only for protocol compatibility; no reads
are supplied and it degenerates to 0.5, not a strong comparison.

Recommendation: one next held-out single-skill interaction per learner; fixed
catalog from publisher contents, no invented prerequisites. Production ranker
uses replayed mastery, actual novelty, neutral unknown interest/difficulty and
no graph links. Compare same eligible pool with deterministic degree/title
tie-break and development-only skill popularity. Unobserved alternatives are
unlabelled, not proven irrelevant. This is descriptive next-interaction ranking
under the original platform's exposure policy, NOT pedagogical optimality,
causal gain, prerequisite validity, or recommendation acceptance. Return zero
when the real next skill is excluded; never remove failures from denominator.

Report Brier/ECE and cold/history strata, Precision/Recall/NDCG@5/MRR, cases,
learners, coverage, paired learner-cluster 95% bootstrap intervals (2,000 draws,
seed 20260906), failures and negative results. Test is frozen before running;
do not tune v2 from these results. Raw data stays ignored in the worktree.

## N3 RSS-500 v1

Publisher AKSW N3 collection, RSS-500.ttl at pinned Git SHA in public-data/n3-commit.txt;
CC BY-NC-SA 4.0 per repository README. Original reference links and notInWiki
labels are used without relabelling. Query is original annotated mention;
the production mapper has no contextual disambiguator. Candidate vocabulary
is the union of linked DBpedia entity titles decoded from resource IDs; no
test mentions become aliases, no label is supplied as NodeSlug/SourceRef.
This is an optimistic closed-vocabulary diagnostic (all linked targets present),
not end-to-end entity retrieval. Natural notInWiki cases test rejection; no
artificial removal of candidates or fabricated unrelated sentences.

Union source documents connected by repeated normalized mention into components;
hash each component for 20% development / 80% test, keeping repeated strings and
source sentences together. Production thresholds remain frozen. Bootstrap by
component; report stratum counts and failure examples. Ambiguous_surface means
one surface has multiple original entity labels. This evidence applies to English
entity mention-to-page matching and publisher NIL labels, not Chinese personal
memory-to-course semantics. No new human annotation or inter-annotator agreement
is claimed. Sources attempted but unavailable: MPI KORE50 (403), Yovisto mirror
(502), KIT KORE50-DYWC (404); record these separately, not as evaluated data.

## 2026-09-06 时间审计勘误（不调生产参数）

初版开发基线误聚合了开发用户全时间记录，可能晚于个别预测截止时间。修正版对每个案例仅使用 `end < cutoff` 的开发记录，开发自身评估还排除同一学习者；仍排除全部留出bundle。测试分组、样本、结果标签和生产算法不变。旧运行保留，最终基线来自 `public-study/20260906T100542Z`。这是查看测试结果后的方法修复，必须披露，不能冒称首次盲测。
