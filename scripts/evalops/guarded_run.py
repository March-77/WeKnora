"""Single-run entry for explicit recovery/degradation work and legacy wrappers.

Remote opt-in always reserves the full ceiling in the existing campaign before
the CLI is invoked. A repeated identity is rejected; resume by receipt instead.
"""
import argparse
from pathlib import Path

from campaign import reserve
from datasets import canonical
from suite import binary, command, read


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--config", type=Path, required=True)
    p.add_argument("--output", type=Path, required=True)
    p.add_argument("--baseline")
    p.add_argument("--allow-paid", action="store_true")
    p.add_argument("--budget", type=Path)
    p.add_argument("--campaign", type=Path)
    p.add_argument("--stage")
    p.add_argument("--timeout", default="30m")
    args = p.parse_args()
    if args.output.exists():
        p.error("output exists; recover its receipt rather than resubmit")
    import yaml
    config = yaml.safe_load(args.config.read_text(encoding="utf-8"))
    if args.allow_paid and (not args.budget or not args.campaign or not args.stage):
        p.error("remote run requires budget, campaign and stage")
    config["budget"] = read(args.budget) if args.budget else dict(config["budget"])
    config["budget"]["allowPaid"] = args.allow_paid
    cli = binary()
    if args.allow_paid:
        allocation = reserve(args.campaign, args.stage, str(args.output.resolve()), config["budget"])
    args.output.mkdir(parents=True)
    if args.allow_paid:
        (args.output / "campaign-allocation.json").write_bytes(canonical(allocation))
    target = args.config.parent / ("benchmark.guarded." + args.output.name + ".yaml")
    with target.open("xb") as out:
        out.write(canonical(config))
    argv = [cli, "eval", "run", "--config", target, "--wait", "--timeout", args.timeout,
            "--output", args.output / "result", "--format", "json"]
    if args.baseline:
        argv += ["--baseline", args.baseline]
    return command(argv, log=args.output / "cli.log")


if __name__ == "__main__":
    raise SystemExit(main())
