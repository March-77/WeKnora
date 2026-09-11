#!/usr/bin/env python3
"""Explicit one-command acceptance after environment/model provisioning.

This runs tests and evaluations. Merely reading/importing this file does not.
"""
import argparse
import os
from pathlib import Path
import subprocess
import sys

from suite import ROOT


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--profile", choices=["quick", "full"], default="quick")
    p.add_argument("--output", type=Path, required=True)
    p.add_argument("--baselines", type=Path, required=True)
    p.add_argument("--cache", type=Path, required=True)
    p.add_argument("--download", action="store_true")
    p.add_argument("--accept-unverified-license", action="store_true")
    p.add_argument("--allow-paid", action="store_true")
    p.add_argument("--budget", type=Path)
    p.add_argument("--campaign", type=Path)
    p.add_argument("--stage", choices=["quick", "paired", "degradation", "recovery", "rerank", "full"])
    args = p.parse_args()
    for key in ["WEKNORA_HOST", "WEKNORA_API_KEY", "EVALOPS_EMBEDDING_MODEL_ID", "EVALOPS_CHAT_MODEL_ID"]:
        if not os.environ.get(key):
            p.error(f"missing {key}")
    if args.output.exists():
        p.error("use a new output directory")
    if args.allow_paid and (not args.budget or not args.campaign or not args.stage):
        p.error("remote opt-in requires reviewed budget, existing campaign, and authorized stage")
    common = [sys.executable, ROOT / "scripts/evalops/suite.py"]
    steps = [common + ["test", "--output", args.output / "tests"],
             common + ["prepare", "--profile", args.profile, "--cache", args.cache,
                       "--output", args.output / "bundles", "--embedding", os.environ["EVALOPS_EMBEDDING_MODEL_ID"],
                       "--generation", os.environ["EVALOPS_CHAT_MODEL_ID"]]
             + (["--download"] if args.download else [])
             + (["--accept-unverified-license"] if args.accept_unverified_license else []),
             common + ["run", "--input", args.output / "bundles", "--output", args.output / "results", "--baselines", args.baselines]
             + (["--allow-paid", "--budget", args.budget, "--campaign", args.campaign, "--stage", args.stage] if args.allow_paid else [])]
    for step in steps:
        result = subprocess.run([str(x) for x in step], cwd=ROOT)
        if result.returncode:
            return result.returncode
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
