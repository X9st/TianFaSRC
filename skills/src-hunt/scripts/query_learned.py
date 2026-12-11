#!/usr/bin/env python3
import argparse
import json
from collections import defaultdict
from pathlib import Path
from typing import Dict, List

ROOT = Path(__file__).resolve().parents[1]
LEARNED = ROOT / "skills" / "skill" / "知识库" / "语料库"


def iter_jsonl():
    for path in sorted(LEARNED.glob("*.jsonl")):
        with path.open("r", encoding="utf-8", errors="ignore") as handle:
            for line_no, line in enumerate(handle, start=1):
                line = line.strip()
                if not line:
                    continue
                try:
                    item = json.loads(line)
                except json.JSONDecodeError:
                    continue
                yield path.name, line_no, item


def item_text(item: dict) -> str:
    parts = [
        item.get("type", ""),
        item.get("methodology_id", ""),
        item.get("name", ""),
        item.get("value", ""),
        item.get("source", ""),
        item.get("notes", ""),
        " ".join(item.get("tags", [])),
        " ".join(item.get("sources", [])),
        json.dumps(item, ensure_ascii=False),
    ]
    return "\n".join(str(p) for p in parts)


def search(terms: List[str], limit: int) -> Dict:
    lowered = [t.lower() for t in terms if t.strip()]
    matches = []
    source_counts = defaultdict(int)
    type_counts = defaultdict(int)

    for file_name, line_no, item in iter_jsonl():
        haystack = item_text(item)
        haystack_lower = haystack.lower()
        if all(term.lower() in haystack_lower for term in lowered):
            record = {
                "file": file_name,
                "line": line_no,
                "type": item.get("type"),
                "methodology_id": item.get("methodology_id"),
                "name": item.get("name"),
                "value": item.get("value"),
                "source": item.get("source"),
                "tags": item.get("tags", []),
                "notes": item.get("notes", ""),
                "signals": item.get("signals", [])[:8],
                "workflow": item.get("workflow", [])[:8],
                "evidence_required": item.get("evidence_required", [])[:8],
            }
            if len(matches) < limit:
                matches.append(record)
            type_counts[item.get("type", "unknown")] += 1
            for src in item.get("sources", []) or [item.get("source", "")]:
                if src:
                    source_counts[src] += 1

    return {
        "query": terms,
        "total_matches": sum(type_counts.values()),
        "type_counts": dict(sorted(type_counts.items())),
        "top_sources": [
            {"source": source, "count": count}
            for source, count in sorted(source_counts.items(), key=lambda x: (-x[1], x[0]))[:20]
        ],
        "matches": matches,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description="Search authorized-security-audit learned JSONL dictionaries.")
    parser.add_argument("terms", nargs="+", help="Terms to search. All terms must match.")
    parser.add_argument("--limit", type=int, default=30)
    args = parser.parse_args()
    print(json.dumps(search(args.terms, args.limit), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
