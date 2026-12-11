#!/usr/bin/env python3
import argparse
import json
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
LEARNED = ROOT / "skills" / "skill" / "知识库" / "语料库"
FUZZ_DICT_DIR = ROOT / "bin"

TYPE_TO_FILE = {
    "api_path": "api_paths.jsonl",
    "directory": "directories.jsonl",
    "parameter": "parameters.jsonl",
    "header": "headers.jsonl",
    "identifier": "identifiers.jsonl",
    "crypto_pattern": "crypto_patterns.jsonl",
    "framework_fingerprint": "framework_fingerprints.jsonl",
    "evidence_rule": "evidence_rules.jsonl",
    "methodology": "methodologies.jsonl",
    "remediation_pattern": "remediation_patterns.jsonl",
}

FUZZ_DICTS = {
    "property_api": "property_api.txt",
    "action_variants": "actions.txt",
    "infra_endpoints": "infra_endpoints.txt",
    "spring_boot_system_api": "spring-boot-paths.txt",
}


def target_file(item_type: str) -> Path:
    if item_type not in TYPE_TO_FILE:
        raise SystemExit(f"Unsupported type: {item_type}. Choose one of: {', '.join(TYPE_TO_FILE)}")
    LEARNED.mkdir(parents=True, exist_ok=True)
    return LEARNED / TYPE_TO_FILE[item_type]


from typing import List, Dict


def parse_tags(tags: str) -> List[str]:
    return [tag.strip() for tag in tags.split(",") if tag.strip()]


def load_items(path: Path) -> List[Dict]:
    if not path.exists():
        return []
    items = []
    with path.open("r", encoding="utf-8") as handle:
        for line in handle:
            line = line.strip()
            if not line:
                continue
            try:
                items.append(json.loads(line))
            except json.JSONDecodeError:
                continue
    return items


def add_item(args: argparse.Namespace) -> None:

    path = target_file(args.type)
    items = load_items(path)
    normalized_value = args.value.strip()
    for item in items:
        if item.get("type") == args.type and item.get("value") == normalized_value:
            changed = False
            tags = set(item.get("tags", []))
            for tag in parse_tags(args.tags):
                if tag not in tags:
                    item.setdefault("tags", []).append(tag)
                    changed = True
            if args.source and args.source not in item.get("sources", []):
                item.setdefault("sources", []).append(args.source)
                changed = True
            if args.notes:
                existing = item.get("notes", "")
                if args.notes not in existing:
                    item["notes"] = (existing + " | " + args.notes).strip(" |")
                    changed = True
            if changed:
                write_items(path, items)
                print(f"updated {args.type}: {normalized_value}")
            else:
                print(f"exists {args.type}: {normalized_value}")
            return

    record = {
        "type": args.type,
        "value": normalized_value,
        "source": args.source,
        "sources": [args.source] if args.source else [],
        "tags": parse_tags(args.tags),
        "notes": args.notes,
        "created_at": datetime.now(timezone.utc).date().isoformat(),
    }
    with path.open("a", encoding="utf-8") as handle:
        handle.write(json.dumps(record, ensure_ascii=False, sort_keys=True) + "\n")
    print(f"added {args.type}: {normalized_value}")


def write_items(path: Path, items: List[Dict]) -> None:
    with path.open("w", encoding="utf-8") as handle:
        for item in items:
            handle.write(json.dumps(item, ensure_ascii=False, sort_keys=True) + "\n")


def list_items(args: argparse.Namespace) -> None:
    paths = [target_file(args.type)] if args.type else sorted(LEARNED.glob("*.jsonl"))
    for path in paths:
        if not path.exists():
            continue
        for item in load_items(path):
            print(json.dumps(item, ensure_ascii=False, sort_keys=True))


def fuzz_dict_add(args: argparse.Namespace) -> None:
    if args.dict_name not in FUZZ_DICTS:
        raise SystemExit(f"Unknown dict: {args.dict_name}. Choose one of: {', '.join(sorted(FUZZ_DICTS))}")
    FUZZ_DICT_DIR.mkdir(parents=True, exist_ok=True)
    dict_path = FUZZ_DICT_DIR / FUZZ_DICTS[args.dict_name]
    existing = set()
    if dict_path.exists():
        with dict_path.open("r", encoding="utf-8") as f:
            existing = {line.strip() for line in f if line.strip()}
    added = []
    skipped = []
    for entry in args.entries:
        normalized = entry.strip()
        if not normalized:
            continue
        if normalized in existing:
            skipped.append(normalized)
        else:
            existing.add(normalized)
            added.append(normalized)
    if added:
        with dict_path.open("a", encoding="utf-8") as f:
            for entry in added:
                f.write(entry + "\n")
    for entry in added:
        print(f"added to {args.dict_name}: {entry}")
    for entry in skipped:
        print(f"exists in {args.dict_name}: {entry}")


def fuzz_dict_list(args: argparse.Namespace) -> None:
    if args.dict_name and args.dict_name not in FUZZ_DICTS:
        raise SystemExit(f"Unknown dict: {args.dict_name}. Choose one of: {', '.join(sorted(FUZZ_DICTS))}")
    if args.dict_name:
        dict_names = [args.dict_name]
    else:
        dict_names = sorted(FUZZ_DICTS)
    for name in dict_names:
        dict_path = FUZZ_DICT_DIR / FUZZ_DICTS[name]
        if not dict_path.exists():
            continue
        print(f"=== {name} ({FUZZ_DICTS[name]}) ===")
        with dict_path.open("r", encoding="utf-8") as f:
            for line in f:
                if line.strip():
                    print(line.strip())


def main() -> None:
    parser = argparse.ArgumentParser(description="Maintain learned audit dictionaries for the authorized-security-audit skill.")
    subparsers = parser.add_subparsers(dest="command", required=True)

    add = subparsers.add_parser("add")
    add.add_argument("--type", required=True, choices=sorted(TYPE_TO_FILE))
    add.add_argument("--value", required=True)
    add.add_argument("--source", default="")
    add.add_argument("--tags", default="")
    add.add_argument("--notes", default="")
    add.set_defaults(func=add_item)

    list_cmd = subparsers.add_parser("list")
    list_cmd.add_argument("--type", choices=sorted(TYPE_TO_FILE))
    list_cmd.set_defaults(func=list_items)

    fuzz_add = subparsers.add_parser("fuzz-dict", help="Add entries to API fuzz dictionaries")
    fuzz_add.add_argument("--dict", dest="dict_name", required=True, choices=sorted(FUZZ_DICTS))
    fuzz_add.add_argument("entries", nargs="+", help="Entries to add to the dictionary")
    fuzz_add.set_defaults(func=fuzz_dict_add)

    fuzz_list = subparsers.add_parser("fuzz-list", help="List entries in API fuzz dictionaries")
    fuzz_list.add_argument("--dict", dest="dict_name", choices=sorted(FUZZ_DICTS))
    fuzz_list.set_defaults(func=fuzz_dict_list)

    args = parser.parse_args()
    args.func(args)


if __name__ == "__main__":
    main()
