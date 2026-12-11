#!/usr/bin/env python3
import argparse
import json
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
LEARN = ROOT / "scripts" / "learn.py"
ALLOWED_TYPES = {
    "api_path", "directory", "parameter", "header", "identifier",
    "crypto_pattern", "framework_fingerprint", "evidence_rule", "remediation_pattern",
    "methodology",
}


def main() -> None:
    parser = argparse.ArgumentParser(description="Promote only user-confirmed findings from a project into the skill learning store.")
    parser.add_argument("--project", type=Path, required=True)
    parser.add_argument("--confirmed-file", type=Path)
    parser.add_argument("--yes-i-confirm", action="store_true", help="Required gate: only run after the user confirms the vulnerabilities exist.")
    args = parser.parse_args()

    if not args.yes_i_confirm:
        raise SystemExit("Refusing to learn: pass --yes-i-confirm only after the user confirms the findings are real.")

    confirmed = args.confirmed_file or args.project / "09_confirmed_learning" / "confirmed_findings.jsonl"
    if not confirmed.exists():
        raise SystemExit(f"Confirmed learning file not found: {confirmed}")

    promoted = 0
    skipped = 0
    for line in confirmed.read_text(encoding="utf-8").splitlines():
        if not line.strip():
            continue
        item = json.loads(line)
        if item.get("confirmed_by_user") is not True:
            skipped += 1
            continue
        item_type = item.get("type")
        value = item.get("value")
        if item_type not in ALLOWED_TYPES or not value:
            skipped += 1
            continue
        cmd = [
            sys.executable, str(LEARN),
            "add",
            "--type", item_type,
            "--value", value,
            "--source", item.get("source", f"confirmed:{args.project.name}"),
            "--tags", ",".join(item.get("tags", [])),
            "--notes", item.get("notes", ""),
        ]
        subprocess.run(cmd, check=True)
        promoted += 1

    print(json.dumps({"promoted": promoted, "skipped": skipped}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
