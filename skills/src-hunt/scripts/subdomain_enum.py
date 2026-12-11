#!/usr/bin/env python3
"""
子域名枚举工具 - 整合多来源
用法:
  python subdomain_enum.py --domain jd.com --output subdomains.txt
  python subdomain_enum.py --domain jd.com --sources crtsh,fofa,hackertarget
  python subdomain_enum.py --domain jd.com --probe   # 可选: httpx探活
可选环境变量:
  FOFA_EMAIL + FOFA_KEY  (启用fofa来源)
  VT_API_KEY             (启用virustotal来源)
"""

import argparse
import csv
import json
import os
import re
import socket
import sys
from urllib.parse import urlparse

try:
    import requests
    from requests.packages.urllib3.exceptions import InsecureRequestWarning
    requests.packages.urllib3.disable_warnings(InsecureRequestWarning)
except ImportError:
    print("[ERROR] requests未安装: pip install requests")
    sys.exit(1)

ALL_SOURCES = ["crtsh", "hackertarget", "fofa", "virustotal"]


def normalize_sub(domain, raw):
    """从原始记录中提取合法子域名, 并校验属于该根域"""
    subs = set()
    for token in re.split(r"[\n,]", raw):
        token = token.strip().lstrip("*.").lower()
        if not token:
            continue
        if token == domain or token.endswith("." + domain):
            subs.add(token)
    return subs


def source_crtsh(domain):
    """crt.sh 证书透明度"""
    subs = set()
    url = f"https://crt.sh/?q=%.{domain}&output=json"
    try:
        r = requests.get(url, verify=False, timeout=30)
        if r.status_code == 200 and r.text.strip().startswith("["):
            for item in r.json():
                name = item.get("name_value", "")
                subs |= normalize_sub(domain, name)
        else:
            print(f"  [crtsh] 非预期响应 status={r.status_code}")
    except Exception as e:
        print(f"  [crtsh] 错误: {e}")
    return subs


def source_hackertarget(domain):
    """Hackertarget hostsearch"""
    subs = set()
    url = f"https://api.hackertarget.com/hostsearch/?q={domain}"
    try:
        r = requests.get(url, timeout=20)
        if r.status_code == 200 and "API count" not in r.text and "error" not in r.text.lower():
            for line in r.text.splitlines():
                name = line.split(",")[0].strip()
                subs |= normalize_sub(domain, name)
        else:
            print(f"  [hackertarget] 限制或错误: {r.text[:120]}")
    except Exception as e:
        print(f"  [hackertarget] 错误: {e}")
    return subs


def source_fofa(domain):
    """FOFA: domain="<domain>" 取 host 字段"""
    subs = set()
    email = os.environ.get("FOFA_EMAIL")
    key = os.environ.get("FOFA_KEY")
    if not email or not key:
        print("  [fofa] 跳过: 缺少 FOFA_EMAIL / FOFA_KEY")
        return subs
    import base64
    query = f'domain="{domain}"'
    qbase64 = base64.b64encode(query.encode("utf-8")).decode("utf-8")
    params = {"email": email, "key": key, "qbase64": qbase64, "fields": "host", "size": 100, "page": 1}
    try:
        r = requests.get("https://fofa.info/api/v1/search/all", params=params, verify=False, timeout=30)
        data = r.json()
        if data.get("error") in (False, 0):
            for row in data.get("results", []) or []:
                host = row[0] if row else ""
                # host 可能是 http://sub.domain:port
                parsed = urlparse(host if "://" in host else "//" + host, scheme="http")
                subs |= normalize_sub(domain, parsed.hostname or "")
    except Exception as e:
        print(f"  [fofa] 错误: {e}")
    return subs


def source_virustotal(domain):
    """VirusTotal 域名报告"""
    subs = set()
    api_key = os.environ.get("VT_API_KEY")
    if not api_key:
        print("  [virustotal] 跳过: 缺少 VT_API_KEY")
        return subs
    url = f"https://www.virustotal.com/vtapi/v2/domain/report"
    try:
        r = requests.get(url, params={"apikey": api_key, "domain": domain}, timeout=30)
        if r.status_code == 200:
            data = r.json()
            for s in data.get("subdomains", []) or []:
                subs |= normalize_sub(domain, s)
    except Exception as e:
        print(f"  [virustotal] 错误: {e}")
    return subs


def probe_alive(subs, timeout=5):
    """简易探活: 优先http(s), 回退DNS解析"""
    alive = []
    for sub in subs:
        ok = False
        for scheme in ("https", "http"):
            try:
                r = requests.get(f"{scheme}://{sub}", verify=False, timeout=timeout,
                                 allow_redirects=False)
                if r.status_code < 500:
                    alive.append({"subdomain": sub, "url": f"{scheme}://{sub}",
                                  "status": r.status_code, "title": extract_title(r.text)})
                    ok = True
                    break
            except Exception:
                continue
        if not ok:
            try:
                socket.gethostbyname(sub)
                alive.append({"subdomain": sub, "url": "", "status": 0, "title": "(DNS only)"})
            except Exception:
                pass
    return alive


def extract_title(html):
    m = re.search(r"<title[^>]*>(.*?)</title>", html, re.IGNORECASE | re.DOTALL)
    return m.group(1).strip()[:200] if m else ""


def main():
    parser = argparse.ArgumentParser(description="子域名枚举工具 - 整合多来源")
    parser.add_argument("--domain", required=True, help="根域名, 如 jd.com")
    parser.add_argument("--sources", default="crtsh,hackertarget",
                        help=f"数据来源(逗号分隔), 可选: {','.join(ALL_SOURCES)} (默认 crtsh,hackertarget)")
    parser.add_argument("--probe", action="store_true", help="启用httpx探活(请求http/https)")
    parser.add_argument("--output", "-o", help="输出TXT文件路径(每行一个子域名)")
    parser.add_argument("--json", dest="json_out", help="输出JSON文件路径(含来源/探活结果)")
    args = parser.parse_args()

    domain = args.domain.strip().lower().lstrip(".")
    requested = [s.strip() for s in args.sources.split(",") if s.strip()]
    bad = [s for s in requested if s not in ALL_SOURCES]
    if bad:
        print(f"[ERROR] 未知来源: {bad}, 可选: {ALL_SOURCES}")
        sys.exit(1)

    print(f"[*] 枚举子域名: {domain} | 来源: {requested}")
    dispatch = {
        "crtsh": source_crtsh,
        "hackertarget": source_hackertarget,
        "fofa": source_fofa,
        "virustotal": source_virustotal,
    }

    by_source = {}
    all_subs = set()
    for src in requested:
        print(f"[>] {src} 查询中...")
        found = dispatch[src](domain)
        by_source[src] = sorted(found)
        all_subs |= found
        print(f"    {src}: +{len(found)} (累计去重 {len(all_subs)})")

    result = sorted(all_subs)
    print(f"\n[OK] 共发现 {len(result)} 个子域名")

    # TXT 输出
    txt = args.output or f"subdomains_{domain}.txt"
    with open(txt, "w", encoding="utf-8") as f:
        for s in result:
            f.write(s + "\n")
    print(f"[OK] TXT -> {txt}")

    # JSON 输出
    if args.json_out:
        payload = {
            "domain": domain,
            "total": len(result),
            "by_source": by_source,
            "subdomains": result,
        }
        if args.probe:
            print("[*] 探活中(httpx)...")
            payload["alive"] = probe_alive(result)
            print(f"    存活: {len(payload['alive'])}/{len(result)}")
        with open(args.json_out, "w", encoding="utf-8") as f:
            json.dump(payload, f, ensure_ascii=False, indent=2)
        print(f"[OK] JSON -> {args.json_out}")


if __name__ == "__main__":
    main()
