#!/usr/bin/env python3
r"""
fetch_assets.py - 纯下载工具，不做分析判断
仅供AI审计时批量下载JS/SourceMap/HTML等静态资源用。
分析和判断由AI自己完成，脚本不代替思考。

用法:
  # 下载单个URL
  python fetch_assets.py --url https://example.com/js/app.js --output E:\AI\项目\01_crawl\js

  # 批量下载（从文件读取URL列表）
  python fetch_assets.py --urls-file urls.txt --output E:\AI\项目\01_crawl\js

  # 下载页面中所有JS链接
  python fetch_assets.py --page https://example.com/ --output E:\AI\项目\01_crawl\js

  # 尝试下载SourceMap
  python fetch_assets.py --sourcemap https://example.com/js/app.js --output E:\AI\项目\01_crawl\sourcemaps
"""

import argparse
import json
import os
import re
import ssl
import sys
import urllib.error
import urllib.request
from urllib.parse import urljoin, urlparse
from datetime import datetime


def http_get(url, timeout=15):
    """标准库 GET，返回 (status, content_bytes, text)。失败抛异常。"""
    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    req = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
    try:
        with urllib.request.urlopen(req, timeout=timeout, context=ctx) as resp:
            body = resp.read()
            return resp.status, body, body.decode("utf-8", "ignore")
    except urllib.error.HTTPError as e:
        return e.code, b"", ""


def fetch(url, output_dir, filename=None):
    try:
        st, body, _ = http_get(url)
        if st != 200:
            print(f"  [{st}] {url}")
            return None
        if not filename:
            filename = re.sub(r'[^\w\-.]', '_', urlparse(url).path.split("/")[-1] or "index")
        filepath = os.path.join(output_dir, filename)
        with open(filepath, "wb") as f:
            f.write(body)
        print(f"  [OK] {url} -> {filename} ({len(body)}B)")
        return filepath
    except Exception as e:
        print(f"  [ERR] {url} -> {e}")
        return None


def extract_js_links(html, base_url):
    links = []
    for m in re.finditer(r'(?:src|href)\s*=\s*["\']([^"\']+\.(?:js|mjs|css|map))["\']', html, re.IGNORECASE):
        links.append(urljoin(base_url, m.group(1)))
    for m in re.finditer(r'sourceMappingURL\s*=\s*(\S+)', html):
        path = m.group(1).rstrip()
        if not path.startswith("data:"):
            links.append(urljoin(base_url, path))
    return list(dict.fromkeys(links))


def main():
    parser = argparse.ArgumentParser(description="纯下载工具")
    parser.add_argument("--url", help="下载单个URL")
    parser.add_argument("--urls-file", help="从文件读取URL列表(每行一个)")
    parser.add_argument("--page", help="下载页面中所有JS链接")
    parser.add_argument("--sourcemap", help="下载JS对应的SourceMap(.map)")
    parser.add_argument("--output", required=True, help="输出目录")
    args = parser.parse_args()

    os.makedirs(args.output, exist_ok=True)
    urls = []

    if args.url:
        urls = [args.url]
    elif args.urls_file:
        with open(args.urls_file, "r") as f:
            urls = [l.strip() for l in f if l.strip() and not l.startswith("#")]
    elif args.page:
        st, body, text = http_get(args.page)
        if st == 200:
            urls = extract_js_links(text, args.page)
            html_path = os.path.join(args.output, "page.html")
            with open(html_path, "wb") as f:
                f.write(body)
            print(f"  [OK] page.html ({len(body)}B)")
            print(f"  发现 {len(urls)} 个资源链接")
        else:
            print(f"  [{st}] 无法访问 {args.page}")
            sys.exit(1)
    elif args.sourcemap:
        js_url = args.sourcemap
        st, body, text = http_get(js_url)
        if st == 200:
            sm_match = re.search(r'sourceMappingURL\s*=\s*(\S+)', text)
            if sm_match:
                sm_path = sm_match.group(1).rstrip()
                if not sm_path.startswith("data:"):
                    sm_url = urljoin(js_url, sm_path)
                    urls = [sm_url]
                    js_path = os.path.join(args.output, re.sub(r'[^\w\-.]', '_', urlparse(js_url).path.split("/")[-1]))
                    with open(js_path, "wb") as f:
                        f.write(body)
                    print(f"  [OK] JS已保存, SourceMap URL: {sm_url}")
                else:
                    print("  SourceMap是内联的(data:URL)")
                    sys.exit(0)
            else:
                print("  未找到sourceMappingURL")
                sys.exit(0)
        else:
            print(f"  [{st}] 无法访问 {js_url}")
            sys.exit(1)

    for url in urls:
        fetch(url, args.output)


if __name__ == "__main__":
    main()
