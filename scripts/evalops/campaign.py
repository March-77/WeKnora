"""Durable, conservative cross-run allocation; never refunds ambiguous work.

This allocates whole server-side run ceilings before submission. The server's
durable budget then limits all calls/recovery inside that allocation. All runs
and experiments of one deployment must use this same database and authorization.
This is not a provider bill or an account-wide restriction on other software.
"""
import json
import sqlite3
from contextlib import closing
from pathlib import Path

from datasets import canonical, digest


def reserve(campaign, stage, identity, budget):
    """Require the existing campaign ledger; never create a replacement at an entry point."""
    if not campaign or not stage:
        raise ValueError("remote execution requires --campaign and --stage")
    campaign = Path(campaign).resolve(strict=True)
    authorization = json.loads(campaign.read_text(encoding="utf-8"))
    state = campaign.parent / authorization["state_file"]
    if state.resolve().parent != campaign.parent or not state.is_file():
        raise ValueError("existing adjacent campaign state is required; do not reset allocation history")
    return allocate(state, authorization, stage, identity, budget["maxCostNanos"], budget["currency"])


def allocate(database, authorization, stage, identity, ceiling, currency):
    if authorization.get("authorized") is not True:
        raise ValueError("campaign budget has no explicit authorization")
    if not authorization.get("authorization_reference"):
        raise ValueError("campaign requires a recorded user authorization reference")
    if currency != authorization.get("currency") or type(ceiling) is not int or ceiling <= 0:
        raise ValueError("invalid allocation or currency mismatch")
    limits = authorization.get("stages", {})
    if stage not in limits or type(limits[stage]) is not int or limits[stage] <= 0:
        raise ValueError("stage is outside the authorized scope")
    total = authorization.get("max_cost_nanos")
    if type(total) is not int or total <= 0:
        raise ValueError("campaign requires an explicit cumulative ceiling")
    database = Path(database)
    database.parent.mkdir(parents=True, exist_ok=True)
    with closing(sqlite3.connect(database, timeout=30)) as db, db:
        db.execute("PRAGMA synchronous=FULL")
        db.execute("CREATE TABLE IF NOT EXISTS authorization (id INTEGER PRIMARY KEY, fingerprint TEXT NOT NULL, snapshot TEXT NOT NULL)")
        db.execute("CREATE TABLE IF NOT EXISTS allocations (identity TEXT PRIMARY KEY, stage TEXT NOT NULL, ceiling INTEGER NOT NULL, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)")
        db.execute("BEGIN IMMEDIATE")
        fingerprint = digest(canonical(authorization))
        saved = db.execute("SELECT fingerprint FROM authorization WHERE id=1").fetchone()
        if saved and saved[0] != fingerprint:
            raise ValueError("campaign authorization changed; reconcile existing allocations before a reviewed update")
        if not saved:
            db.execute("INSERT INTO authorization VALUES (1,?,?)", (fingerprint, json.dumps(authorization)))
        if db.execute("SELECT 1 FROM allocations WHERE identity=?", (identity,)).fetchone():
            raise ValueError("allocation already exists; recover the receipt, never submit a duplicate run")
        used = db.execute("SELECT COALESCE(SUM(ceiling),0) FROM allocations").fetchone()[0]
        stage_used = db.execute("SELECT COALESCE(SUM(ceiling),0) FROM allocations WHERE stage=?", (stage,)).fetchone()[0]
        if used + ceiling > total or stage_used + ceiling > limits[stage]:
            raise ValueError("cumulative or stage budget exhausted")
        db.execute("INSERT INTO allocations(identity,stage,ceiling) VALUES (?,?,?)", (identity, stage, ceiling))
    return {"stage": stage, "allocated_nanos": ceiling, "campaign_allocated_nanos": used + ceiling,
            "campaign_remaining_nanos": total-used-ceiling, "currency": currency,
            "authorization_sha256": fingerprint, "identity": identity}
