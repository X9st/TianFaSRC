#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
batch_sieve.py — 批量资产初筛器（"筛子"，不是"扫描器"）

对一批资产（域名/URL 列表）做**固定少量**高危路径探测 + 指纹采集，低频只读，
产出 CSV 供排序 → 再对 Top N 转单目标模式深挖。

设计红线（对齐 Iron Rules #2「不轰炸」）：
- 默认 1 req/s 全局限速（--rate 可调；**请勿超过 2**，这是筛子不是扫描器）
- 只探固定路径表（~22 条，--paths 可自定义），**不做字典爆破/fuzz**
- 单次 GET，短超时，不跟重定向链，无写操作
- 逐资产串行 + 间隔；产出可审计 CSV

用法:
  python batch_sieve.py --list assets.txt --output sieve.csv
  python batch_sieve.py --list assets.txt --output sieve.csv --rate 0.5 --timeout 6
  python batch_sieve.py --list assets.txt --output sieve.csv --paths extra.txt
"""
import argparse
import csv
import sys
import time
import urllib.request
import urllib.error
import ssl
from datetime import datetime

# Windows GBK 控制台兼容：打印 ★/⚠ 等字符不再 UnicodeEncodeError 崩溃（2026-10-16 实测修复）
try:
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
except Exception:
    pass

# 固定高危路径表（从 djskill 知识蒸馏——只保留"命中即高价值"的少量路径）
DEFAULT_PATHS = [
    # Swagger / API 文档
    "/swagger-ui.html", "/swagger-ui/index.html", "/swagger/index.html",
    "/v2/api-docs", "/v3/api-docs", "/api-docs", "/openapi.json",
    # Spring actuator
    "/actuator", "/actuator/env", "/actuator/health", "/actuator/heapdump",
    # Druid 监控
    "/druid/index.html",
    # 版本控制泄露
    "/.git/config", "/.svn/entries",
    # 配置/环境
    "/.env", "/config.json",
    # 后台
    "/admin/", "/manage/",
    # 调试
    "/debug", "/console", "/phpinfo.php",
]

# 命中特征（body 关键词 → 判定权重提示）
HIT_HINTS = {
    "swagger": "api-docs（提接口面）", "Swagger": "api-docs",
    "actuator": "actuator（查 env/heapdump）", "heapdump": "heapdump！",
    "druid": "druid 监控", "Druid": "druid 监控",
    "[core]": ".git 泄露！", "repositoryformatversion": ".git 泄露！",
    "DB_": ".env 凭据！", "APP_KEY": ".env 凭据！",
    "phpinfo": "phpinfo", "phpMyAdmin": "phpMyAdmin",
}

UA = "Mozilla/5.0 (compatible; djskill-sieve/1.0; low-rate; read-only)"
CTX = ssl.create_default_context()
CTX.check_hostname = False
CTX.verify_mode = ssl.CERT_NONE

last_req = [0.0]

def throttled_get(url, timeout, rate):
    """低频 GET：全局限速 + 短超时 + 不跟重定向链"""
    wait = (1.0 / rate) - (time.time() - last_req[0])
    if wait > 0:
        time.sleep(wait)
    req = urllib.request.Request(url, headers={"User-Agent": UA}, method="GET")
    try:
        last_req[0] = time.time()
        with urllib.request.urlopen(req, timeout=timeout, context=CTX) as r:
            body = r.read(65536)  # 只读前 64KB 做特征判断
            return r.status, dict(r.headers), body
    except urllib.error.HTTPError as e:
        try:
            body = e.read(65536)
        except Exception:
            body = b""
        return e.code, dict(e.headers or {}), body
    except Exception as e:
        return None, {}, str(e).encode("utf-8", "ignore")

def classify(status, headers, body):
    """返回 (是否命中, 提示)。
    规则：200 才做关键词判定（大小写不敏感）；401/403/500 只报"端点存在"；
    404 及其他一律不命中（防 WAF/CDN 404 页回显路径造成的关键词误报）。
    """
    if status is None:
        return False, ""
    btxt = body.decode("utf-8", "ignore").lower()
    if status == 200:
        for kw, hint in HIT_HINTS.items():
            if kw.lower() in btxt:
                return True, "★ " + hint
        return True, "端点存在（200，无特征词——SPA 兜底需复核）"
    if status in (401, 403, 500):
        return True, "端点存在（%d，受保护/穿透）" % status
    return False, ""

def norm_asset(a):
    a = a.strip()
    if not a or a.startswith("#"):
        return None
    if not a.startswith(("http://", "https://")):
        a = "https://" + a
    return a.rstrip("/")

def main():
    ap = argparse.ArgumentParser(description="批量资产初筛器（低频只读）")
    ap.add_argument("--list", required=True, help="资产列表文件（一行一个域名/URL）")
    ap.add_argument("--output", default="sieve.csv", help="输出 CSV")
    ap.add_argument("--rate", type=float, default=1.0, help="每秒请求数（默认 1，勿超 2）")
    ap.add_argument("--timeout", type=float, default=6.0, help="单请求超时秒（默认 6）")
    ap.add_argument("--paths", help="追加自定义路径文件（一行一个 /path）")
    ap.add_argument("--fingerprint-only", action="store_true", help="只采根路径指纹，不探高危路径")
    args = ap.parse_args()

    if args.rate > 2:
        print("[WARN] rate=%.1f 超过建议上限 2（铁律 #2：不轰炸）。3 秒后继续…" % args.rate)
        time.sleep(3)

    assets = []
    with open(args.list, encoding="utf-8") as f:
        for line in f:
            a = norm_asset(line)
            if a:
                assets.append(a)
    if not assets:
        print("[ERROR] 资产列表为空")
        sys.exit(1)

    paths = list(DEFAULT_PATHS)
    if args.paths:
        with open(args.paths, encoding="utf-8") as f:
            paths += [l.strip() for l in f if l.strip().startswith("/")]

    print("资产 %d 个 × 路径 %d 条 = %d 请求，限速 %.1f req/s（预计 %.0f 秒）"
          % (len(assets), 0 if args.fingerprint_only else len(paths),
             len(assets) * (1 if args.fingerprint_only else len(paths)),
             args.rate, len(assets) * (1 if args.fingerprint_only else len(paths)) / args.rate))

    rows = []
    spa_warn = []
    _csvf = open(args.output, "w", newline="", encoding="utf-8-sig")
    _csvw = csv.DictWriter(_csvf, fieldnames=["asset", "path", "status", "len", "hint", "note"])
    _csvw.writeheader()
    for i, asset in enumerate(assets, 1):
        # 1) 根路径指纹
        st, hd, bd = throttled_get(asset, args.timeout, args.rate)
        title = ""
        if st and bd:
            t = bd.decode("utf-8", "ignore")
            if "<title>" in t.lower():
                try:
                    title = t.lower().split("<title>")[1].split("</title>")[0].strip()[:80]
                except Exception:
                    pass
        fp = " | ".join(filter(None, [
            ("status=%s" % st) if st else "DEAD",
            hd.get("Server", ""), hd.get("X-Powered-By", ""), title]))
        rows.append({"asset": asset, "path": "/", "status": st or "", "len": len(bd) if bd else 0,
                     "hint": "指纹", "note": fp})
        _csvw.writerow(rows[-1]); _csvf.flush()
        print("[%d/%d] %s → %s" % (i, len(assets), asset, fp))

        if args.fingerprint_only:
            continue
        # 2) 高危路径
        n200 = 0
        nreq = 0
        for p in paths:
            st2, hd2, bd2 = throttled_get(asset + p, args.timeout, args.rate)
            nreq += 1
            if st2 == 200:
                n200 += 1
            hit, hint = classify(st2, hd2, bd2)
            if hit:
                rows.append({"asset": asset, "path": p, "status": st2 or "", "len": len(bd2) if bd2 else 0,
                             "hint": hint, "note": (hd2.get("Content-Type", "") or "")[:60]})
                _csvw.writerow(rows[-1]); _csvf.flush()
                print("    ★ HIT %s → %s %s" % (p, st2, hint))
        # SPA 兜底检测：全 200 = 疑似路由回退，命中可信度降级
        if nreq and n200 == nreq:
            spa_warn.append(asset)
            print("    ⚠ %s 全部 %d 条路径均 200 = 疑似 SPA 兜底，命中需逐条复核" % (asset, nreq))

    _csvf.close()
    print("\n完成：%d 行 → %s（%s）" % (len(rows), args.output, datetime.now().strftime("%Y-%m-%d %H:%M")))
    if spa_warn:
        print("⚠ SPA 兜底嫌疑 %d 个（全路径 200，命中需复核）：%s" % (len(spa_warn), " / ".join(spa_warn[:5])))
    print("下一步：按 hint 排序挑 Top N → 转单目标模式深挖（SKILL.md §五 批量模式）")

if __name__ == "__main__":
    main()
