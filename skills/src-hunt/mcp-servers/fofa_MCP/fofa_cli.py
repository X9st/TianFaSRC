#!/usr/bin/env python3
"""FOFA CLI fallback.

MCP server 不可用（或 Claude Code 未连上 fofa）时，用这个脚本直接查。
凭据仍只从环境变量 / .env 读取，不要在命令行历史里写 Key。

用法：
  uv run --directory mcp-servers/fofa_MCP python fofa_cli.py \
      --query 'domain="example.com" && status_code!=403' --page 1 --size 100

  uv run --directory mcp-servers/fofa_MCP python fofa_cli.py \
      --domain example.com --fields host,ip,port,title,server --json
"""

from __future__ import annotations

import argparse
import asyncio
import json
import sys

from fofa import DEFAULT_FIELDS, get_alerts


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description="FOFA CLI fallback (MCP 不可用时)")
    p.add_argument("--query", default="", help="原样 FOFA 语法；非空时优先")
    p.add_argument("--domain", default="")
    p.add_argument("--ip", default="")
    p.add_argument("--port", default="")
    p.add_argument("--host", default="")
    p.add_argument("--body", default="")
    p.add_argument("--icon-hash", default="")
    p.add_argument("--icp", default="")
    p.add_argument("--status-code", default="", help="默认空=不筛状态码；只查 200 时传 200")
    p.add_argument("--page", type=int, default=1)
    p.add_argument("--size", type=int, default=100)
    p.add_argument("--fields", default=DEFAULT_FIELDS)
    p.add_argument("--json", action="store_true", help="输出完整 JSON（含 raw_results）")
    p.add_argument("--raw", action="store_true", help="只输出 raw_results 数组")
    return p


async def run(args: argparse.Namespace) -> int:
    result = await get_alerts(
        query=args.query,
        domain=args.domain,
        ip=args.ip,
        port=args.port,
        host=args.host,
        body=args.body,
        icon_hash=args.icon_hash,
        icp=args.icp,
        status_code=args.status_code,
        page=args.page,
        size=args.size,
        fields=args.fields,
    )

    if not isinstance(result, dict) or (
        "results" not in result and "raw_results" not in result
    ):
        print(json.dumps(result, ensure_ascii=False, indent=2))
        return 2 if isinstance(result, dict) and "error" in result else 0

    if args.raw:
        print(json.dumps(result.get("raw_results") or [], ensure_ascii=False, indent=2))
        return 0

    if args.json:
        print(json.dumps(result, ensure_ascii=False, indent=2))
        return 0

    print(
        f"query: {result.get('query')}\n"
        f"account: {result.get('account_used')}\n"
        f"page: {result.get('page')} size: {result.get('size')} count: {result.get('count')}\n"
    )
    print(result.get("data") or "")
    return 0


def main() -> None:
    parser = build_parser()
    args = parser.parse_args()
    try:
        raise SystemExit(asyncio.run(run(args)))
    except KeyboardInterrupt:
        raise SystemExit(130)
    except Exception as exc:  # noqa: BLE001
        print(f"fofa_cli error: {exc}", file=sys.stderr)
        raise SystemExit(1)


if __name__ == "__main__":
    main()
