#!/usr/bin/env python3
"""Compare two fixed-workload replay files from scripts/c1replay.sh."""
import json
import sys


def totals(path):
    data = json.load(open(path))
    cases = data.get("cases", [])
    out = {"tokens_in": 0, "tokens_out": 0, "tokens": 0, "tools": 0, "findings": 0, "out_of_case": 0}
    rows = []
    for case in cases:
        usage = case.get("usage") or {}
        row = {
            "case": case.get("case_id"),
            "status": case.get("status"),
            "tokens_in": usage.get("input_tokens", 0) or 0,
            "tokens_out": usage.get("output_tokens", 0) or 0,
            "tokens": usage.get("tokens", 0) or 0,
            "tools": usage.get("tool_calls", 0) or 0,
            "findings": len(case.get("findings") or []),
            "out_of_case": (case.get("audit_delta") or {}).get("out_of_case", 0) or 0,
        }
        rows.append(row)
        for key in out:
            out[key] += row[key]
    return rows, out


def main():
    if len(sys.argv) != 3:
        raise SystemExit("usage: c1compare.py <baseline.json> <candidate.json>")
    left_rows, left = totals(sys.argv[1])
    right_rows, right = totals(sys.argv[2])
    print(f"{'metric':<12}{'baseline':>10}{'candidate':>11}{'delta':>9}")
    for key in ("tokens_in", "tokens_out", "tokens", "tools", "findings", "out_of_case"):
        delta = right[key] - left[key]
        pct = f"{delta / left[key] * 100:+.1f}%" if left[key] else "-"
        print(f"{key:<12}{left[key]:>10}{right[key]:>11}{pct:>9}")
    by_case = {row["case"]: row for row in right_rows}
    for row in left_rows:
        other = by_case.get(row["case"], {})
        print(f"  {row['case']}: tokens {row['tokens']} -> {other.get('tokens', '?')}, tools {row['tools']} -> {other.get('tools', '?')}")


if __name__ == "__main__":
    main()
