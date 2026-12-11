#!/usr/bin/env python3
"""
Hunter API 资产测绘工具 (奇安信鹰图)
用法:
  python hunter_api.py --query domain.suffix="jd.com" --size 100 --output assets.csv
  python hunter_api.py --query 'web.title="登录" && domain.suffix="jd.com"' --size 200
需要环境变量 HUNTER_API_KEY
"""

import argparse
import base64
import csv
import json
import os
import ssl
import sys
import urllib.parse
import urllib.request

HUNTER_API = "https://hunter.qianxin.com/openApi/search"
PAGE_SIZE_MAX = 100  # Hunter单页最大100条
CSV_FIELDS = ["url", "domain", "ip", "port", "protocol", "title", "status_code", "server"]


def fetch_page(api_key, query_b64, page, page_size, is_web=1):
    """获取一页数据, 返回 (data, error)"""
    params = {
        "api-key": api_key,
        "search": query_b64,
        "page": page,
        "page_size": page_size,
        "is_web": is_web,
    }
    url = HUNTER_API + "?" + urllib.parse.urlencode(params)
    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    try:
        req = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
        with urllib.request.urlopen(req, timeout=30, context=ctx) as resp:
            raw = resp.read().decode("utf-8", "ignore")
    except Exception as e:
        return None, f"网络错误: {e}"
    try:
        return json.loads(raw), None
    except ValueError:
        return None, f"返回非JSON: {raw[:200]}"


def extract_server(item):
    """从component列表中提取server/组件名"""
    components = item.get("component") or []
    for comp in components:
        if isinstance(comp, dict):
            name = comp.get("name") or ""
            if name:
                return name
    return ""


def main():
    parser = argparse.ArgumentParser(description="Hunter(奇安信)API 资产测绘工具")
    parser.add_argument("--query", required=True, help='Hunter搜索语法, 如 domain.suffix="jd.com"')
    parser.add_argument("--size", type=int, default=100, help="获取总条数(默认100)")
    parser.add_argument("--page-size", type=int, default=PAGE_SIZE_MAX,
                        help=f"每页条数(默认{PAGE_SIZE_MAX}, 上限100)")
    parser.add_argument("--is-web", type=int, default=1, choices=[1, 2, 3],
                        help="资产类型: 1=web(默认) 2=非web 3=全部")
    parser.add_argument("--output", "-o", help="输出CSV文件路径(不指定则打印到终端)")
    args = parser.parse_args()

    api_key = os.environ.get("HUNTER_API_KEY")
    if not api_key:
        print("[ERROR] 缺少环境变量 HUNTER_API_KEY")
        print('  Windows: set HUNTER_API_KEY=your_key')
        print('  Linux:   export HUNTER_API_KEY=your_key')
        sys.exit(1)

    query_b64 = base64.b64encode(args.query.encode("utf-8")).decode("utf-8")
    total_want = args.size
    page_size = min(args.page_size, PAGE_SIZE_MAX)
    collected = []
    page = 1

    while len(collected) < total_want:
        want = min(page_size, total_want - len(collected))
        data, err = fetch_page(api_key, query_b64, page, want, args.is_web)
        if err:
            print(f"[ERROR] {err}")
            sys.exit(1)

        code = data.get("code")
        if code != 200:
            msg = data.get("message", "未知错误")
            print(f"[ERROR] Hunter API错误(code={code}): {msg}")
            mlow = str(msg).lower()
            if "额度" in str(msg) or "quota" in mlow or "limit" in mlow:
                print("  提示: 可能是API额度用尽或频率超限, 请稍后重试")
            if "key" in mlow or "auth" in mlow or "api-key" in mlow:
                print("  提示: 请检查 HUNTER_API_KEY 是否正确")
            sys.exit(1)

        payload = data.get("data") or {}
        arr = payload.get("arr") or []
        if not arr:
            print(f"[INFO] 第{page}页无数据, 停止翻页")
            break

        collected.extend(arr)
        total_available = payload.get("total", 0)
        print(f"[INFO] 第{page}页 获取{len(arr)}条, 累计{len(collected)}/{total_want} (总匹配{total_available})")

        if len(arr) < want:
            break
        page += 1

    # 输出
    if args.output:
        with open(args.output, "w", newline="", encoding="utf-8-sig") as f:
            writer = csv.writer(f)
            writer.writerow(CSV_FIELDS)
            for item in collected:
                writer.writerow([
                    item.get("url", ""),
                    item.get("domain", ""),
                    item.get("ip", ""),
                    item.get("port", ""),
                    item.get("protocol", ""),
                    item.get("web_title", "") or item.get("title", ""),
                    item.get("status_code", ""),
                    extract_server(item),
                ])
        print(f"[OK] 写入 {len(collected)} 条到 {args.output}")
    else:
        print(f"\n=== 共 {len(collected)} 条 ===")
        print("\t".join(CSV_FIELDS))
        for item in collected:
            print("\t".join(str(item.get(k, "")) for k in
                           ["url", "domain", "ip", "port", "protocol",
                            "web_title", "status_code", "server"]) +
                  "\t" + extract_server(item))


if __name__ == "__main__":
    main()
