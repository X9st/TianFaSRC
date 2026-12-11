#!/usr/bin/env python3
import argparse
import json
import re
from datetime import datetime
from pathlib import Path

SKILL_DIR = Path(__file__).resolve().parents[1]
DEFAULT_PROJECT_ROOT = SKILL_DIR.parent


def sanitize_name(name: str) -> str:
    name = re.sub(r'[<>:"/\\|?*]+', "_", name.strip())
    name = re.sub(r"\s+", "_", name)
    return name[:80] or "audit_project"


def main() -> None:
    parser = argparse.ArgumentParser(description="Create a governed audit project workspace next to the djskill folder.")
    parser.add_argument("name", help="Learning/project name, used as folder name under the workspace root")
    parser.add_argument("--root", type=Path, default=DEFAULT_PROJECT_ROOT)
    args = parser.parse_args()

    project = args.root / sanitize_name(args.name)
    dirs = [
        "00_input",
        "01_assets",
        "02_framework_crypto",
        "03_api_catalog",
        "04_attack_surface",
        "05_tests",
        "06_findings",
        "07_repro",
        "08_report",
        "09_confirmed_learning",
        "logs",
    ]
    for d in dirs:
        (project / d).mkdir(parents=True, exist_ok=True)

    meta = {
        "project_name": args.name,
        "project_dir": str(project),
        "created_at": datetime.now().isoformat(timespec="seconds"),
        "rule": "Store all files for this target under this directory. Do not write target artifacts to external historical-report corpora or skill reference folders.",
    }
    (project / "project.json").write_text(json.dumps(meta, ensure_ascii=False, indent=2), encoding="utf-8")
    (project / "03_api_catalog" / "api_catalog.md").write_text(
        "# API Catalog\n\n| API ID | Method | Path | Function | Auth | Params | Produces IDs | Consumes IDs | Sensitive Fields | Test Notes |\n|---|---|---|---|---|---|---|---|---|---|\n",
        encoding="utf-8",
    )
    (project / "09_confirmed_learning" / "confirmed_findings.jsonl").write_text("", encoding="utf-8")
    print(project)


if __name__ == "__main__":
    main()
