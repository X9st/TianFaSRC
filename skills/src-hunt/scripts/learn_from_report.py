#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""learn_from_report.py — 从已落盘报告回流语料（适配本技能 8 块报告格式）

用法:
  python scripts/learn_from_report.py --task "C:/Users/me/Desktop/某集团_SRC挖洞"           # 只产候选
  python scripts/learn_from_report.py --task "...\u67d0\u96c6\u56e2_SRC\u6316\u6d1e" --confirm   # 追加进语料库

设计:
  1. 默认**只读报告** + 写 `<任务>/语料候选.jsonl`，不动全局语料库
  2. `--confirm` 才追加到 `skills/skill/知识库/语料库/` 的 methodologies.jsonl / api_paths.jsonl
  3. 新条目 confidence=low、confirmed_by_user=false，等人工复核后再改高
  4. 只抽"能复用"的：标题、等级、类型、接口、危害一句话；不抽包内 PII
"""
import argparse
import json
import re
import sys
from datetime import date
from pathlib import Path

SKILL_ROOT = Path(__file__).resolve().parents[1]
CORPUS = SKILL_ROOT / "skills" / "skill" / "\u77e5\u8bc6\u5e93" / "\u8bed\u6599\u5e93"

TYPE_HINTS = [
    ("SQL\u6ce8\u5165", ["sql", "injection", "\u6ce8\u5165", "\u5e26\u5e93"]),
    ("SSRF", ["ssrf", "\u670d\u52a1\u7aef\u8bf7\u6c42\u4f2a\u9020", "\u5143\u6570\u636e"]),
    ("XSS", ["xss", "\u8de8\u7ad9"]),
    ("RCE", ["rce", "\u547d\u4ee4\u6267\u884c", "\u4ee3\u7801\u6267\u884c", "getshell"]),
    ("IDOR/\u8d8a\u6743", ["idor", "\u8d8a\u6743", "\u672a\u6388\u6743", "\u6a2a\u5411", "\u7ad6\u5411"]),
    ("\u8ba4\u8bc1\u7ed5\u8fc7/\u63a5\u7ba1", ["\u767b\u5f55\u7ed5\u8fc7", "\u63a5\u7ba1", "\u4efb\u610f\u767b\u5f55", "\u6539\u5bc6", "\u7ed5\u8fc7\u8ba4\u8bc1"]),
    ("\u6587\u4ef6\u4e0a\u4f20/\u5199\u5165", ["\u4e0a\u4f20", "\u5199\u5165", "\u4efb\u610f\u6587\u4ef6\u5199"]),
    ("\u8def\u5f84\u7a7f\u8d8a/\u4efb\u610f\u6587\u4ef6\u8bfb", ["\u7a7f\u8d8a", "\u4efb\u610f\u6587\u4ef6\u8bfb", "\u6587\u4ef6\u8bfb\u53d6", "lfi"]),
    ("\u4fe1\u606f\u6cc4\u9732", ["\u4fe1\u606f\u6cc4\u9732", "\u654f\u611f\u4fe1\u606f", "\u6cc4\u9732", "\u6570\u636e\u6cc4\u9732"]),
    ("\u4e1a\u52a1\u903b\u8f91/\u8d44\u91d1", ["\u903b\u8f91", "\u4ef7\u683c", "\u4f18\u60e0\u5238", "\u5e93\u5b58", "\u8d44\u91d1", "\u652f\u4ed8", "\u8ba2\u5355"]),
    ("\u7ade\u6001", ["\u7ade\u6001", "\u5e76\u53d1", "\u8d85\u5356", "\u91cd\u590d\u9886\u53d6"]),
]


def infer_type(text: str) -> str:
    low = text.lower()
    for name, keys in TYPE_HINTS:
        if any(k.lower() in low for k in keys):
            return name
    return "\u672a\u5206\u7c7b"


def parse_report(md: Path):
    txt = md.read_text(encoding="utf-8", errors="replace")
    lines = [ln.strip() for ln in txt.splitlines()]
    title = next((ln.lstrip("# ").strip() for ln in lines if ln and not ln.startswith(("\u76ee\u6807", "\u6f0f\u6d1e\u7b49\u7ea7", "---"))), md.stem)
    level = ""
    for i, ln in enumerate(lines):
        if ln.startswith("\u6f0f\u6d1e\u7b49\u7ea7"):
            level = ln.split("\uff1a")[-1].split(":")[-1].strip()
            break
    if not level:
        for lv in ("\u4e25\u91cd", "\u9ad8\u5371", "\u4e2d\u5371"):
            if lv in txt[:400]:
                level = lv
                break
    paths = []
    in_list = False
    for ln in lines:
        if ln.startswith("\u6d89\u53ca\u63a5\u53e3\u6e05\u5355"):
            in_list = True
            continue
        if in_list:
            if ln.startswith(("\u590d\u73b0\u6b65\u9aa4", "#", "\u6f0f\u6d1e\u63cf\u8ff0")):
                break
            m = re.search(r"(https?://[^\s\u3002\uff0c\uff1b]+|/[A-Za-z0-9_\-./{}$]+)", ln)
            if m:
                paths.append(m.group(1))
    return {
        "title": title,
        "level": level,
        "type": infer_type(title + " " + txt[:1200]),
        "paths": list(dict.fromkeys(paths))[:20],
        "report": md.name,
    }


def append_jsonl(path: Path, rows):
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a", encoding="utf-8") as f:
        for r in rows:
            f.write(json.dumps(r, ensure_ascii=False) + "\n")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--task", required=True, help="\u4efb\u52a1\u76ee\u5f55\uff08\u542b \u62a5\u544a/ \u5b50\u76ee\u5f55\uff09")
    ap.add_argument("--confirm", action="store_true", help="\u786e\u8ba4\u540e\u624d\u8ffd\u52a0\u8fdb\u8bed\u6599\u5e93")
    args = ap.parse_args()

    task = Path(args.task).expanduser()
    rep_dir = task / "\u62a5\u544a"
    if not rep_dir.is_dir():
        print(f"[!] \u6ca1\u627e\u5230 {rep_dir}", file=sys.stderr)
        return 2

    reports = sorted(p for p in rep_dir.glob("*.md") if p.is_file())
    if not reports:
        print("[!] \u62a5\u544a/\u4e0b\u6ca1\u6709 .md")
        return 0

    rows, path_rows = [], []
    for md in reports:
        info = parse_report(md)
        rows.append({
            "created_at": date.today().isoformat(),
            "type": "methodology",
            "value": f"{info['type']} | {info['title']} | \u7b49\u7ea7:{info['level'] or '\u672a\u6807'}",
            "notes": f"\u6765\u81ea\u62a5\u544a {info['report']}\uff1b\u4ec5\u4f5c\u7ebf\u7d22\uff0c\u9700\u4eba\u5de5\u6838\u5bf9\u540e\u624d\u7b97\u8bed\u6599",
            "source": task.name,
            "sources": [task.name],
            "tags": ["from_report", "low_confidence"],
            "confidence": "low",
            "confirmed_by_user": False,
        })
        for p in info["paths"]:
            path_rows.append({
                "created_at": date.today().isoformat(),
                "type": "api_path",
                "value": p,
                "notes": f"\u51fa\u5904\uff1a{info['report']}",
                "source": task.name,
                "sources": [task.name],
                "tags": ["from_report", "low_confidence"],
                "confidence": "low",
                "confirmed_by_user": False,
            })

    pend = task / "\u8bed\u6599\u5019\u9009.jsonl"
    append_jsonl(pend, rows)
    print(f"[\u4e2d\u95f4] \u62a5\u544a {len(reports)} \u7bc7\uff0c\u5019\u9009 {len(rows)} \u6761\u2192 {pend}")

    if args.confirm:
        append_jsonl(CORPUS / "methodologies.jsonl", rows)
        append_jsonl(CORPUS / "api_paths.jsonl", path_rows)
        print(f"[\u5df2\u786e\u8ba4] \u8ffd\u52a0 {len(rows)} \u6761 methodologies + {len(path_rows)} \u6761 api_paths \u2192 {CORPUS}")
    else:
        print("[\u672a\u786e\u8ba4] \u53ea\u5199\u5019\u9009\u3002\u770b\u8fc7\u89c9\u5f97\u5bf9\uff0c\u52a0 --confirm \u91cd\u8dd1\u3002")
    return 0


if __name__ == "__main__":
    sys.exit(main())
