#!/usr/bin/env python3
"""知识库检索器：中文 bigram + 英文词元 + BM25 排序。纯标准库，零依赖。

为什么要有它：知识库靠"模型看路由表自己决定读哪篇"，没有召回保证。
本脚本把 61 篇 md 按 `##` 节切成块建倒排索引，用 BM25 打分，
模型拿到「文件 + 节标题 + 行号」后定点 Read，不必通读整篇。

用法：
    python scripts/kb_search.py "订单 越权 未授权"          # 文本输出
    python scripts/kb_search.py "sql 注入 orderBy" --json   # 结构化输出
    python scripts/kb_search.py "签名" --file 移动端 --top 5
    python scripts/kb_search.py --build                     # 重建索引缓存
    python scripts/kb_search.py --stats                     # 看索引规模

设计：
    - 分词：中文取 2-gram（"越权测试" → 越权/权测/测试），英文/数字按词切
    - 排序：BM25(k1=1.5, b=0.75)，节级打分
    - 同义词：SYNONYMS 内置表，扩展词权重 ×0.7
    - 厂商降权：VENDOR_NOISE 里的词权重 ×0.35 —— 查"强智 注入"时不该被厂商名主导
    - 索引缓存：bin/kb_index.json，源文件更新后自动重建
"""

import argparse
import json
import math
import re
import sys
from collections import defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
KB = ROOT / "skills" / "skill" / "知识库"
INDEX_CACHE = ROOT / "bin" / "kb_index.json"

CJK_RE = re.compile(r"[\u4e00-\u9fff]+")
WORD_RE = re.compile(r"[a-z0-9][a-z0-9_.\-/]*")
HEAD_RE = re.compile(r"^#{1,3} ")

# 厂商产品名：查询里出现时降权，避免厂商名压过技法词
VENDOR_NOISE = {
    "用友", "致远", "泛微", "金智", "正方", "强智", "新中新", "国子", "苏迪", "帆软",
    "若依", "亿信", "蓝凌", "通达", "万户", "红帆", "协众", "金蝶", "浪潮", "华天",
    "jeecgboot", "ruoyi", "seeyon", "weaver", "landray", "kingosoft", "zfsoft",
    "wisedu", "tongda", "yonyou", "kingdee", "inspur", "fanruan", "e-cology",
    "e-office", "e-bridge", "zentao", "禅道", "xxl-job", "showdoc", "apipost",
}

# 同义扩展：左为常见说法，右为知识库里可能用的写法
SYNONYMS = {
    "越权": ["idor", "bola", "bfla", "水平越权", "垂直越权", "未授权访问"],
    "idor": ["越权", "bole", "换id", "对象引用"],
    "未授权": ["unauth", "unauthorized", "免登录", "匿名", "无认证"],
    "注入": ["injection", "sqli", "sql注入", "命令注入", "ssti", "表达式注入"],
    "sqli": ["sql注入", "注入", "报错注入", "盲注", "布尔注入", "时间注入"],
    "sql注入": ["sqli", "注入", "orderby", "order by", "union"],
    "反序列化": ["deserialization", "gadget", "利用链", "java原生"],
    "接管": ["rce", "命令执行", "远程代码执行", "getshell", "拿shell"],
    "rce": ["接管", "命令执行", "远程代码执行", "getshell"],
    "越权测试": ["idor", "换id", "对象图"],
    "ssrf": ["服务端请求伪造", "内网探测", "元数据", "imds"],
    "元数据": ["imds", "169.254", "sts", "云凭据"],
    "文件读取": ["任意文件读取", "lfi", "路径穿越", "path traversal", "任意文件下载"],
    "路径穿越": ["lfi", "文件读取", "目录穿越", "../"],
    "上传": ["upload", "文件上传", "webshell", "解析"],
    "签名": ["sign", "signature", "签名墙", "x-s", "加签", "验签"],
    "小程序": ["wxapkg", "微信小程序", "分包", "appsecret"],
    "客户端": ["cef", "electron", "webview", "桌面端", "frameapi"],
    "白盒": ["代码审计", "源码审计", "审计", "静态分析"],
    "攻击链": ["组合", "升链", "串联", "chain"],
    "缓存": ["cache", "缓存投毒", "缓存欺骗", "cdn"],
    "走私": ["smuggling", "请求走私", "cl.te", "te.cl"],
    "jwt": ["令牌", "token", "签名绕过", "alg none", "kid"],
    "oauth": ["sso", "单点登录", "授权码", "redirect_uri"],
    "竞态": ["race", "并发", "条件竞争", "竞态条件"],
    "参数": ["parameter", "参数名", "入参", "query"],
    "订单": ["order", "交易", "支付", "金额", "价格"],
    "验证码": ["captcha", "短信", "限速", "爆破"],
}


# 短语归一：同一概念的多种写法折叠成一个 token，否则 orderby 匹配不上 "order by"
PHRASE_NORMALIZE = [
    ("order  by", "orderby"), ("order_by", "orderby"), ("order by", "orderby"),
    ("time-based", "timebased"), ("time based", "timebased"),
    ("cl.te", "clte"), ("te.cl", "tecl"), ("cl te", "clte"), ("te cl", "tecl"),
    ("x-s-common", "xscommon"),
    ("path traversal", "pathtraversal"), ("directory traversal", "pathtraversal"),
    ("access_token", "accesstoken"), ("redirect_uri", "redirecturi"),
]

# 厂商名里的通用后缀：查「苏迪科技云盘」时，"科技"不该抢"云盘"的分
GENERIC_SUFFIX = {
    "科技", "系统", "平台", "信息", "技术", "公司", "有限", "网络", "软件",
    "股份", "集团", "大学", "学院", "学校", "中心", "服务", "管理", "数据",
}


def tokenize(text: str, drop_generic: bool = False) -> list:
    """中文 2-gram + 英文/数字词元；drop_generic=True 时丢弃厂商通用后缀词。"""
    low = text.lower()
    for a, b in PHRASE_NORMALIZE:
        low = low.replace(a, b)
    toks = []
    for m in CJK_RE.finditer(low):
        seg = m.group()
        if len(seg) == 1:
            toks.append(seg)
        else:
            for i in range(len(seg) - 1):
                bg = seg[i:i + 2]
                if drop_generic and bg in GENERIC_SUFFIX:
                    continue
                toks.append(bg)
    for m in WORD_RE.finditer(low):
        w = m.group()
        if len(w) >= 2:
            toks.append(w)
    return toks


def split_sections(path: Path):
    """按 # / ## / ### 切节，返回 [{file,title,start,end,text}]。"""
    rel = path.relative_to(ROOT).as_posix()
    lines = path.read_text(encoding="utf-8", errors="ignore").splitlines()
    out, cur, buf = [], None, []
    for i, line in enumerate(lines, 1):
        if HEAD_RE.match(line):
            if cur and buf:
                cur["end"] = i - 1
                cur["text"] = "\n".join(buf)
                out.append(cur)
            cur = {"file": rel, "title": line.lstrip("# ").strip(), "start": i}
            buf = [line]
        else:
            buf.append(line)
    if cur and buf:
        cur["end"] = len(lines)
        cur["text"] = "\n".join(buf)
        out.append(cur)
    return out


def build_index():
    docs = []
    skipped = 0
    for p in sorted(KB.rglob("*.md")):
        for sec in split_sections(p):
            # 纯标题节（只有 `# 大标题` 没有正文）不参与竞争：
            # 它的 tf 全来自标题，BM25 长度归一化会给它虚高分，实测把
            # 「ORDER BY/sortColumn」这种真货挤到后面。
            body = "\n".join(sec["text"].splitlines()[1:])
            body_toks = tokenize(body)
            # 含代码块的节一律保留：payload 原文就是「标题 + 几行代码」，
            # 按 token 数过滤会把 12-ssti 里 ## 2.1 FreeMarker 这类整节误杀。
            if len(body_toks) < 20 and "```" not in body:
                skipped += 1
                continue
            toks = tokenize(sec["title"] + "\n" + body)
            if not toks:
                continue
            tf = defaultdict(int)
            for t in toks:
                tf[t] += 1
            docs.append({
                "file": sec["file"],
                "title": sec["title"],
                "start": sec["start"],
                "end": sec["end"],
                "len": len(toks),
                "tf": dict(tf),
                "head": sec["text"][:200].replace("\n", " ").strip(),
            })
    df = defaultdict(int)
    for d in docs:
        for t in d["tf"]:
            df[t] += 1
    avgdl = sum(d["len"] for d in docs) / max(len(docs), 1)
    return {
        # 存相对路径：避免把本机绝对路径写进分享包
        "built_from": KB.relative_to(ROOT).as_posix() if str(KB).startswith(str(ROOT)) else "知识库",
        "docs": docs,
        "df": dict(df),
        "avgdl": avgdl,
        "n": len(docs),
        "skipped_stub": skipped,
    }


def cache_is_stale() -> bool:
    if not INDEX_CACHE.exists():
        return True
    newest = max((p.stat().st_mtime for p in KB.rglob("*.md")), default=0)
    return INDEX_CACHE.stat().st_mtime < newest


def load_index(force_build=False):
    if force_build or cache_is_stale():
        idx = build_index()
        INDEX_CACHE.parent.mkdir(parents=True, exist_ok=True)
        INDEX_CACHE.write_text(json.dumps(idx, ensure_ascii=False), encoding="utf-8")
        return idx
    return json.loads(INDEX_CACHE.read_text(encoding="utf-8"))


def vendor_tokens_in(q_lower: str) -> set:
    """查询里出现的厂商名，拆成 bigram 集合（'强智' → {'强智'}，英文名整体保留）。"""
    out = set()
    for v in VENDOR_NOISE:
        if v in q_lower:
            if CJK_RE.fullmatch(v):
                if len(v) > 1:
                    out.update(v[i:i + 2] for i in range(len(v) - 1))
                out.add(v)
            else:
                out.add(v)
    return out


def expand_query(query: str):
    """分词 + 同义扩展 + 厂商降权，返回 [(term_set, weight), ...]。

    返回的是**分组**而不是扁平词表：一个查询词和它的同义词算同一组，
    组内只取最高分累加。否则"注入"会炸出 sqli/命令/ssti/表达 等 8 个词，
    命中越多的节分数越虚高（实测把「排序字段注入」压到「命令执行」下面）。
    降权规则：只有查询同时含技法词时才降厂商词——纯厂商名查询降权等于屏蔽。
    """
    q_lower = query.lower()
    raw = tokenize(query, drop_generic=True)
    vset = vendor_tokens_in(q_lower)
    has_tech = any(t not in vset and t not in GENERIC_SUFFIX for t in raw)

    groups = []
    for t in raw:
        w = 0.35 if (t in vset and has_tech) else 1.0
        groups.append(({t}, w))
        syns = SYNONYMS.get(t, [])
        if syns:
            sg = set()
            for syn in syns:
                sg.update(tokenize(syn))
            sg.discard(t)
            if sg:
                groups.append((sg, w * 0.5))
    return groups


def search(query: str, topk: int = 8, file_filter: str = None):
    idx = load_index()
    n, avgdl = idx["n"], idx["avgdl"] or 1.0
    idf = {t: math.log(1 + (n - c + 0.5) / (c + 0.5)) for t, c in idx["df"].items()}
    qgroups = expand_query(query)
    all_terms = set().union(*(g for g, _ in qgroups)) if qgroups else set()
    en_terms = [t for t in all_terms if re.match(r"^[a-z0-9]", t)]
    k1, b = 1.5, 0.75
    scored = []
    for d in idx["docs"]:
        if file_filter and file_filter.lower() not in d["file"].lower():
            continue
        if en_terms and not any(t in d["tf"] for t in en_terms):
            continue
        score, hits = 0.0, []
        dl = max(d["len"], 20)
        title_l = d["title"].lower()
        for grp, w in qgroups:
            best, bestt = 0.0, None
            for t in grp:
                f = d["tf"].get(t)
                if not f:
                    continue
                v = w * idf.get(t, 0) * (f * (k1 + 1)) / (f + k1 * (1 - b + b * dl / avgdl))
                # 标题命中加权：payload 原文是「标题 + 几行代码」，正文短，
                # 不加权会被参数词典那种长表格节压死（实测 SSTI/上传都指错）。
                if t in title_l:
                    v *= 1.6
                if v > best:
                    best, bestt = v, t
            if best:
                score += best
                if bestt not in hits:
                    hits.append(bestt)
        if score > 0:
            scored.append((score, hits, d))
    # 分数为主，命中词数给小幅加成（纯按命中数排会让低分噪音节上位）
    scored.sort(key=lambda x: -(x[0] * (1.0 + 0.12 * (len(x[1]) - 1))))
    return [{
        "score": round(s, 3),
        "file": d["file"],
        "title": d["title"],
        "line_start": d["start"],
        "line_end": d["end"],
        "matched_terms": hits[:8],
        "preview": d["head"][:120],
    } for s, hits, d in scored[:topk]]


def main():
    ap = argparse.ArgumentParser(description="知识库 BM25 检索（中文 bigram）")
    ap.add_argument("query", nargs="*", help="检索词，多个词按空格分")
    ap.add_argument("--top", type=int, default=8)
    ap.add_argument("--file", default=None, help="只搜文件名含该串的文件")
    ap.add_argument("--json", action="store_true")
    ap.add_argument("--build", action="store_true", help="强制重建索引缓存")
    ap.add_argument("--stats", action="store_true")
    args = ap.parse_args()

    if args.build:
        idx = load_index(force_build=True)
        print(f"索引已重建：{idx['n']} 节 / {len(idx['df'])} 词 / avgdl={idx['avgdl']:.0f}")
        print(f"缓存：{INDEX_CACHE}")
        return
    if args.stats:
        idx = load_index()
        files = {d["file"] for d in idx["docs"]}
        print(f"文件 {len(files)} 篇 / 节 {idx['n']} 块 / 词表 {len(idx['df'])}")
        print(f"缓存 {INDEX_CACHE}（{INDEX_CACHE.stat().st_size/1024:.0f} KB）")
        return
    if not args.query:
        ap.print_help()
        sys.exit(2)

    q = " ".join(args.query)
    res = search(q, args.top, args.file)
    if args.json:
        print(json.dumps({"query": q, "hits": res}, ensure_ascii=False, indent=2))
        return
    if not res:
        print(f"0 命中：{q}")
        return
    print(f"查询「{q}」→ {len(res)} 条（按 BM25 降序）\n")
    for i, r in enumerate(res, 1):
        print(f"{i}. [{r['score']}] {r['file']}  L{r['line_start']}-{r['line_end']}")
        print(f"   § {r['title']}")
        print(f"   命中: {','.join(r['matched_terms'])}")
        print(f"   {r['preview'][:80]}")
        print()


if __name__ == "__main__":
    main()
