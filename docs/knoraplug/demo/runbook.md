# Five-minute demo runbook

## Before recording

- Linux Docker runner enabled; trusted proxy and GitHub plugin images pinned by digest.
- SystemAdmin session open at `/platform/system/plugins`.
- Test workspace, empty knowledge base, GitHub fixture token, and ten-file fixture repository ready.
- Run unit/contract tests once; keep CI Docker-security job link available.
- Keep old healthy plugin revision installed for rollback.

## Timeline

**0:00–0:40 — external package and zero source coupling**

Show the standalone GitHub module, public imports, manifest digest, and clean root
diff. Explain that the main repository contains only the generic framework.

**0:40–1:30 — install and lifecycle**

Open Plugin Management, paste manifest/schema, create workspace instance, and
start. Show running state, matched digest, desired/observed generation, health,
network mode, and dynamic `/datasource/types` schema/secret descriptors.

**1:30–2:35 — full then incremental**

Create the GitHub datasource, sync ten files, and show sync counters. Change one
file in the fixture, sync again, and show one blob/item handled and nine skipped.
Open the stored checkpoint and one knowledge result.

**2:35–3:25 — deletion and atomic failure**

Delete one fixture path and show tombstone propagation. Run the send-failure
test and point out that no checkpoint is emitted or committed.

**3:25–4:20 — security boundary**

Show the malicious fixture CI output: raw network, filesystem escape, timeout,
and memory attempts are blocked; allowlisted GitHub works while undeclared
`example.com` is denied. Show non-root/read-only/cap-drop/internal-network
Docker inspection and the audit/event page.

**4:20–5:00 — upgrade, rollback, community handoff**

Install a greater revision, upgrade, show candidate health before traffic switch
and old binding drain, then rollback. Finish with SDK contract test, docs, manifest
reference, CI workflow, editable architecture diagram, and acceptance matrix.

## Failure recovery

- Candidate fails: show failed event; current binding/digest remains active.
- GitHub rate limit: fixture test proves bounded backoff; use prerecorded fixture response.
- Docker unavailable locally: show Linux CI artifacts; macOS is not claimed as isolation target.
- Network/proxy misconfigured: startup must fail closed; never switch to unrestricted network.
