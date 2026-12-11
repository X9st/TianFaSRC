#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""TSRC 漏洞定级速算（djskill）

根据《TSRC漏洞处理和评分标准》V4.2（2026-01-08）的规则，对单个漏洞做：
  - 可报性判断（一票否决项）
  - 危害等级 + 积分区间
  - 现金奖励区间（积分 × 贡献系数，1 安全币 = 5 元）
  - 命中的定级依据 + 提交避坑提示

规则是静态快照，TSRC 规则变动频繁，定稿前务必回看
references/src-platform-rules.md 与《TSRC暂停收录列表》。

用法见 --help。输出 JSON（与 query_learned.py 等脚本一致）。

示例：
  python tsrc_grade.py --product core --vuln rce --vector remote --impact server_perm
  python tsrc_grade.py --product core --vuln sqli --vector remote --sqli_probe_only
  python tsrc_grade.py --product key --vuln ssrf --ssrf-echo full --internal-net
  python tsrc_grade.py --product core --vuln data-leak --sensitive-fields 3 --records 2000000
"""
import argparse
import json
import sys
from typing import Dict, List, Optional, Tuple

# Windows 默认 stdout 可能是 GBK，强制 UTF-8 避免 emoji/生僻字 print 崩溃
try:
    sys.stdout.reconfigure(encoding="utf-8")  # type: ignore[attr-defined]
except Exception:
    pass

# 危害等级 → (积分区间, 贡献系数{product: coef})
LEVELS: Dict[str, Tuple[Tuple[int, int], Dict[str, int]]] = {
    "无": ((0, 0), {"other": 0, "key": 0, "core": 0}),
    "低": ((1, 2), {"other": 4, "key": 12, "core": 22}),
    "中": ((3, 5), {"other": 5, "key": 18, "core": 35}),
    "高": ((6, 8), {"other": 11, "key": 90, "core": 134}),
    "严重": ((9, 10), {"other": 18, "key": 192, "core": 286}),
}

COIN_TO_RMB = 5  # 1 安全币 = 5 元

# 严重漏洞额外现金奖（月度，税后，元）
SEVERE_EXTRA = {"core": (10000, 60000), "key": (10000, 30000), "other": (0, 0)}

PRODUCT_LABEL = {"other": "其他产品", "key": "重点产品", "core": "核心产品"}


def coin_range(level: str, product: str) -> Tuple[int, int]:
    (lo, hi), coefs = LEVELS[level]
    coef = coefs[product]
    return (lo * coef, hi * coef)


def rmb_range(level: str, product: str) -> Tuple[int, int]:
    clo, chi = coin_range(level, product)
    return (clo * COIN_TO_RMB, chi * COIN_TO_RMB)


# ---- 一票否决（不可报 / 不计分）规则 -----------------------------------------
# (key, 描述, 触发条件函数)
def _reject_rules(args) -> List[Tuple[str, str]]:
    out: List[Tuple[str, str]] = []
    if args.no_business_impact:
        out.append(("no_business_impact", "对腾讯业务无实际安全影响，不计分"))
    if args.internal_known_server:
        out.append(("internal_known_server", "服务端漏洞内部已知（工单/Commit/排期早于提交），不奖励"))
    if args.internal_known_client:
        out.append(("internal_known_client", "客户端漏洞内部已知且在整改期内"))
    if args.single_scene_complex_cred:
        out.append(("single_scene_complex_cred",
                    "利用场景单一(仅自身证明)+凭证复杂(8位以上无规则id/单号)，不收"))
    if args.privacy_compliance:
        out.append(("privacy_compliance", "隐私合规类问题，暂不收录"))
    if args.business_expected:
        out.append(("business_expected", "运营预期内/无资金损失/符合产品设计"))
    if args.in_special_campaign:
        out.append(("in_special_campaign", "众测/专项治理中，暂不收录(看暂停收录列表)"))
    if args.llm_content_safety:
        out.append(("llm_content_safety",
                    "大模型内容安全类(越狱/输出恶意内容/幻觉模拟终端)，暂不收录(除非对CIA有可直接验证的额外影响)"))
    if args.theory_only:
        out.append(("theory_only", "仅理论可行/无成功PoC(如只给dnslog的log4j2)，定级[无]"))
    if args.third_party_cve:
        out.append(("third_party_cve", "第三方软件通用漏洞暂停接收(除非同时影响腾讯业务)"))
    return out


# ---- 定级规则（按严重→低 顺序匹配，取最高命中） ------------------------------
# 每条: (等级, 规则key, 描述, 触发函数)
def _grade_rules(args) -> List[Tuple[str, str, str]]:
    R: List[Tuple[str, str, str, bool]] = []

    # 严重
    R.append(("严重", "rce_server_perm", "直接获取核心业务服务器权限(RCE/任意代码执行/SQL注入获系统权限/root/集群权限)",
              args.vuln in ("rce", "code_exec") and args.impact == "server_perm"))
    R.append(("严重", "cvm_cred", "获取可登录CVM的服务器级凭证(AK/SK/证书/密钥)",
              args.vuln == "cred_leak" and args.impact == "cvm_login"))
    R.append(("严重", "severe_pii_leak", "微信/QQ/王者荣耀等大体量平台严重身份信息泄露",
              args.vuln == "data_leak" and args.severe_scale_platform))
    R.append(("严重", "severe_logic_impersonate", "严重逻辑:伪造任意账号发任意内容/任意改密/批量伪造身份",
              args.vuln == "logic" and args.logic_type == "impersonate_mass"))
    R.append(("严重", "direct_cash_over_100k", "直接影响现金:可提现无限制且>10万",
              args.vuln == "logic" and args.cash_amount is not None and args.cash_amount > 100000))

    # 高
    R.append(("高", "stored_xss_steal_id", "存储型XSS(低交互易传播)直接盗取用户身份信息",
              args.vuln == "xss" and args.xss_type == "stored" and args.steals_identity))
    R.append(("高", "sqli_read_schema", "可读表字段名的SQL注入(白帽仅读第一字段前两字符佐证,禁止拖数据)",
              args.vuln == "sqli" and args.vector == "remote"))
    R.append(("高", "unauth_admin", "未授权访问管理平台并使用管理员功能(用户基数>=千人)",
              args.vuln == "unauth" and args.admin_function and args.user_base >= 1000))
    R.append(("高", "data_leak_high", "高风险信息泄露:敏感字段>=3且>1万条",
              args.vuln == "data_leak" and args.sensitive_fields is not None and args.sensitive_fields >= 3
              and args.records is not None and args.records > 10000))
    R.append(("高", "client_rce", "远程获取客户端权限(RCE需证明可执行任意命令)",
              args.vuln == "client_rce" and args.prove_arbitrary_cmd))
    R.append(("高", "ssrf_internal_echo", "可访问腾讯内网且有回显的SSRF",
              args.vuln == "ssrf" and args.internal_net and args.ssrf_echo in ("partial", "full")))
    R.append(("高", "sensitive_idor_mass", "重要系统敏感越权(遍历删改大量用户资源/0交互批量拉群)",
              args.vuln == "idor" and args.mass_operation))
    R.append(("高", "arbitrary_file_rw", "任意文件读写(全站COS任意读写/覆盖)",
              args.vuln == "file_rw" and args.scope == "full"))
    R.append(("高", "client_permanent_dos", "客户端永久DoS(限核心产品)",
              args.vuln == "dos" and args.dos_type == "permanent" and args.product == "core"))
    R.append(("高", "virtual_cash_over_5k", "单用户任意获取/转移现金价值虚拟商品且>5000元",
              args.vuln == "logic" and args.cash_amount is not None and 5000 < args.cash_amount <= 100000))
    R.append(("高", "core_client_sensitive_xss", "核心客户端可获取敏感信息/执行敏感操作的XSS(高6,蠕虫可升级)",
              args.vuln == "xss" and args.product == "core" and args.xss_sensitive_op))

    # 中
    R.append(("中", "interactive_xss_csrf", "需交互获取身份信息(存储型XSS/重要敏感CSRF)",
              args.vuln in ("xss", "csrf") and args.interaction in ("low", "high")))
    R.append(("中", "app_dos", "远程应用DoS(无交互)/内核DoS/客户端敏感XSS",
              args.vuln == "dos" and args.dos_type in ("app", "kernel")))
    R.append(("中", "common_info_leak", "普通信息泄露(客户端明文存密码/QQ密码明文传输/源码压缩包泄露)",
              args.vuln == "info_leak" and args.leak_type == "common"))
    R.append(("中", "subdomain_hijack", "qq.com/tencent.com 子域名劫持",
              args.vuln == "domain_hijack"))
    R.append(("中", "oauth_hijack_click", "需点击交互的OAuth登录/绑定劫持",
              args.vuln == "oauth_hijack"))
    R.append(("中", "ssrf_internal_no_echo", "可访问腾讯内网但无回显的SSRF",
              args.vuln == "ssrf" and args.internal_net and args.ssrf_echo == "none"))
    R.append(("中", "local_code_exec", "本地任意代码执行(溢出/UAF/double free/format string/本地提权/文件关联DLL劫持)",
              args.vuln == "local_rce"))
    R.append(("中", "miniprog_key_leak", "小程序密钥泄露未证明可利用高危API(≤中)",
              args.vuln == "miniprog_key_leak"))
    R.append(("中", "minor_idor", "非重要功能单接口越权(≤中)",
              args.vuln == "idor" and not args.mass_operation))
    R.append(("中", "minor_sqli", "非核心业务/少量敏感数据SQL注入",
              args.vuln == "sqli" and args.product != "core" and not args.sqli_probe_only))
    R.append(("中", "file_read_only", "任意文件读取(不可写)",
              args.vuln == "file_rw" and args.scope == "read_only"))
    R.append(("中", "test_system_perm", "不通内网测试系统服务器权限(≤中)",
              args.vuln == "rce" and args.impact == "test_system_perm"))
    R.append(("中", "jsonp_hijack_sensitive", "敏感信息JSONP劫持",
              args.vuln == "jsonp_hijack"))
    R.append(("中", "local_db_inject", "本地数据库注入(可造成信息泄漏/其他危害)",
              args.vuln == "local_sqli"))
    R.append(("中", "bypass_premium", "绕过限制用高级功能/获取优惠",
              args.vuln == "logic" and args.logic_type == "feature_bypass"))

    # 低
    R.append(("低", "legacy_browser_xss", "仅特定非流行浏览器下获取身份信息的XSS(不收IE等过老浏览器)",
              args.vuln == "xss" and args.legacy_browser))
    R.append(("低", "minor_info_leak", "轻微信息泄露(GitHub非敏感源码密码/SVN/phpinfo/logcat/正确内网账号密码)",
              args.vuln == "info_leak" and args.leak_type == "minor"))
    R.append(("低", "url_redirect", "URL跳转(qq.com/tencent.com/wechat.com重要子域名,需证明无提示跳到钓鱼站)",
              args.vuln == "url_redirect"))
    R.append(("低", "hard_to_exploit", "难利用但有隐患(反射XSS邮箱不适用/DOM XSS/难利用SQL注入/需中间人RCE且有PoC)",
              args.vuln in ("reflect_xss", "dom_xss") or (args.vuln == "sqli" and args.hard_to_exploit)))
    R.append(("低", "client_mem_mod", "客户端内存修改影响单一游戏技能/属性(影响PVP酌情升中)",
              args.vuln == "game_mem_mod"))
    R.append(("低", "blind_ssrf", "blind类SSRF(服务器执行请求但无任何可观察响应差异)",
              args.vuln == "ssrf" and args.ssrf_echo == "blind"))
    R.append(("低", "rate_limit", "频控缺陷(短信轰炸绕过风控单号3分钟50+条/账号密码暴破)",
              args.vuln == "rate_limit"))

    # 无
    R.append(("无", "useless", "无关安全bug/无法利用漏洞/低风险难利用/仅理论/产品预期内RCE等(见速查卡[无]级)",
              args.vuln == "none"))

    return [(lvl, key, desc) for (lvl, key, desc, hit) in R if hit]


def grade(args) -> Dict:
    product = args.product

    # SSRF 特殊：统一按重点业务计分，并按回显定级
    if args.vuln == "ssrf":
        ssrf_map = {"blind": "低", "none": "中", "image": "中", "partial": "高", "full": "高"}
        ssrf_note = {
            "blind": "blind类SSRF → 低 1-2",
            "none": "无回显SSRF → 中 3",
            "image": "仅图片回显SSRF → 中 4",
            "partial": "部分回显SSRF(字数有限,图片回显不算此类) → 高 6",
            "full": "全回显SSRF → 高 7",
        }[args.ssrf_echo]
        level = ssrf_map[args.ssrf_echo]
        # SSRF 不区分业务，按重点计分
        product_for_calc = "key"
        (lo, hi) = {"低": (1, 2), "中": (3, 5), "高": (6, 8)}[level]
        # 细化积分点
        score_point = {"blind": 1, "none": 3, "image": 4, "partial": 6, "full": 7}[args.ssrf_echo]
        hit_rules = [("SSRF专项", "ssrf_echo", ssrf_note)]
    else:
        hits = _grade_rules(args)
        if not hits:
            level = "无"
            (lo, hi) = (0, 0)
            hit_rules = []
            score_point = 0
        else:
            # 取最高等级（严重>高>中>低>无）
            order = ["严重", "高", "中", "低", "无"]
            hits_sorted = sorted(hits, key=lambda x: order.index(x[0]))
            level = hits_sorted[0][0]
            (lo, hi) = LEVELS[level][0]
            hit_rules = [(r[0], r[1], r[2]) for r in hits_sorted]
            score_point = 0

        # 数据泄露按绝对量提级到严重
        if args.vuln == "data_leak" and args.sensitive_fields is not None and args.sensitive_fields >= 3 \
                and args.records is not None and args.records > 1000000:
            level = "严重"
            (lo, hi) = (9, 10)
            hit_rules.insert(0, ("严重", "data_leak_severe", "敏感字段≥3且>100万条 → 严重"))

        product_for_calc = product

    # 一票否决
    rejects = _reject_rules(args)
    reportable = len(rejects) == 0 and level != "无"

    # 现金/安全币
    clo, chi = coin_range(level, product_for_calc) if level != "无" else (0, 0)
    rlo, rhi = rmb_range(level, product_for_calc) if level != "无" else (0, 0)

    extra = None
    if level == "严重":
        elo, ehi = SEVERE_EXTRA[product]
        if ehi > 0:
            extra = {"label": "严重漏洞额外现金奖(月度,税后)", "rmb": [elo, ehi]}

    # 维度扣减提示
    deductions: List[str] = []
    if args.interaction == "high":
        deductions.append("高交互 → 原评分扣减")
    if args.vector == "local":
        deductions.append("本地攻击媒介 → 原评分扣减")
    if args.precondition == "high":
        deductions.append("较高前置条件(需他人账号/管理员/无法猜解id) → 原评分扣减")
    if args.needs_user_interaction_complex:
        deductions.append("利用条件苛刻/场景复杂/影响用户量有限 → 降级处理")

    tips: List[str] = []
    if args.vuln == "sqli":
        tips.append("[红线] SQL注入:白帽仅可读当前表第一字段前两字符作佐证,禁止直接获取用户数据")
    if args.vuln == "xss" and args.xss_type == "stored":
        tips.append("存储型XSS建议用console.log验证,不建议盲打/破坏页面结构payload;多域名同模板同路径仅首个有效")
    if args.vuln == "ssrf":
        tips.append("SSRF用官方测试域名http://tst.woa.com/flag.html 或测试IP http://9.138.237.216/flag.html验证,禁止扫描内网")
        tips.append("SSRF不区分业务性质,统一按重点业务计分;仅能访问域名或IP之一会降级")
    if args.vuln == "cred_leak":
        tips.append("[红线] AK/SK泄漏:严禁自行深入业务验证,验证凭据有效性后交由审核确认影响范围")
    if args.vuln in ("logic",) and args.cash_amount is not None:
        tips.append("金融类需物流单号/虚拟商品id/金额到账截图等实际证明")
    if args.vuln == "rate_limit":
        tips.append("纵向短信轰炸需单号3分钟50+条且绕过风控,横向轰炸不收录")
    if args.vuln == "xss" and not args.steals_identity:
        tips.append("XSS不能获取cookie或以用户身份操作 → 评级不超过[中]")
    if args.vuln == "idor":
        tips.append("同一功能越权增删改查应合并提交,拆分仅首个计分")
    tips.append("申诉窗口:评分后5个工作日内补证明可避免降级,逾期不再调整")
    tips.append("报告四要素:标题(域名+类型)/描述(入口+URL+参数+版本)/复现步骤/修复方案")

    result = {
        "platform": "TSRC",
        "product": {"value": product, "label": PRODUCT_LABEL[product]},
        "reportable": reportable,
        "level": level,
        "score_range": [lo, hi] if level != "无" else [0, 0],
        "coin_range": [clo, chi],
        "rmb_range": [rlo, rhi],
        "coin_to_rmb": COIN_TO_RMB,
        "extra_reward": extra,
        "hit_rules": hit_rules,
        "rejects": [{"key": k, "desc": d} for k, d in rejects],
        "deductions": deductions,
        "tips": tips,
        "note": "规则快照V4.2(2026-01-08),定稿前回看src-platform-rules.md与《TSRC暂停收录列表》",
    }
    if args.vuln == "ssrf":
        result["ssrf"] = {"echo": args.ssrf_echo, "internal_net": args.internal_net, "score_point": score_point,
                          "calc_as": "key(重点业务)"}
    return result


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description="TSRC漏洞定级速算(djskill)。输出JSON。")
    p.add_argument("--product", choices=["other", "key", "core"], default="other",
                   help="产品等级: other其他/key重点/core核心")
    p.add_argument("--vuln", default="none",
                   help="漏洞类型: rce/code_exec/sqli/xss/csrf/ssrf/unauth/idor/data_leak/file_rw/"
                        "dos/logic/cred_leak/client_rce/local_rce/local_sqli/info_leak/domain_hijack/"
                        "oauth_hijack/jsonp_hijack/miniprog_key_leak/url_redirect/reflect_xss/dom_xss/"
                        "game_mem_mod/rate_limit/none")
    # 维度
    p.add_argument("--interaction", choices=["none", "low", "high"], default="none",
                   help="用户交互: none无/low低/high高(高交互扣分)")
    p.add_argument("--vector", choices=["remote", "lan", "local"], default="remote",
                   help="攻击媒介: remote远程网络/lan局域网/local本地(本地扣分)")
    p.add_argument("--precondition", choices=["none", "some", "high"], default="none",
                   help="前置条件: none无/some一定/high较高(较高扣分)")
    # 影响
    p.add_argument("--impact", default="",
                   help="影响: server_perm服务器权限/cvm_login可登录CVM/test_system_perm不通内网测试系统权限")
    p.add_argument("--user-base", type=int, default=0, help="用户基数(未授权管理后台评级用,>=1000为高危门槛)")
    p.add_argument("--sensitive-fields", type=int, default=None, help="敏感字段数(数据泄露定级用)")
    p.add_argument("--records", type=int, default=None, help="泄露记录数(>1万高危,>100万严重)")
    p.add_argument("--cash-amount", type=int, default=None, help="涉及现金/虚拟商品金额(元)(>5000高,>10万严重)")
    # 各类型专用
    p.add_argument("--xss-type", choices=["stored", "reflect", "dom"], default="stored")
    p.add_argument("--steals-identity", action="store_true", help="XSS可盗取用户身份信息")
    p.add_argument("--xss-sensitive-op", action="store_true", help="核心客户端XSS可获取敏感信息/执行敏感操作")
    p.add_argument("--legacy-browser", action="store_true", help="仅特定非流行浏览器下触发")
    p.add_argument("--sqli-probe-only", action="store_true", help="SQL注入仅作字段名佐证(合规)")
    p.add_argument("--hard-to-exploit", action="store_true", help="难利用SQL注入点")
    p.add_argument("--ssrf-echo", choices=["blind", "none", "image", "partial", "full"], default="none",
                   help="SSRF回显: blind/none无回显/image仅图片/partial部分/full全回显")
    p.add_argument("--internal-net", action="store_true", help="可访问腾讯内网")
    p.add_argument("--admin-function", action="store_true", help="未授权访问管理平台并使用管理员功能")
    p.add_argument("--mass-operation", action="store_true", help="越权遍历删改大量用户资源/0交互批量拉群")
    p.add_argument("--scope", choices=["full", "read_only"], default="full", help="文件操作范围: full读写/read_only只读")
    p.add_argument("--dos-type", choices=["app", "kernel", "permanent"], default="app")
    p.add_argument("--logic-type", choices=["impersonate_mass", "feature_bypass", "cash"], default="feature_bypass")
    p.add_argument("--severe-scale-platform", action="store_true", help="微信/QQ/王者荣耀等大体量平台严重身份信息泄露")
    p.add_argument("--prove-arbitrary-cmd", action="store_true", help="客户端RCE已证明可执行任意命令(如ipconfig)")
    p.add_argument("--leak-type", choices=["common", "minor"], default="common")
    # 一票否决
    p.add_argument("--no-business-impact", action="store_true", help="对腾讯业务无实际安全影响")
    p.add_argument("--internal-known-server", action="store_true", help="服务端内部已知")
    p.add_argument("--internal-known-client", action="store_true", help="客户端内部已知且在整改期")
    p.add_argument("--single-scene-complex-cred", action="store_true", help="利用场景单一+凭证复杂")
    p.add_argument("--privacy-compliance", action="store_true", help="隐私合规类")
    p.add_argument("--business-expected", action="store_true", help="运营预期内/符合产品设计")
    p.add_argument("--in-special-campaign", action="store_true", help="众测/专项治理中")
    p.add_argument("--llm-content-safety", action="store_true", help="大模型内容安全类")
    p.add_argument("--theory-only", action="store_true", help="仅理论可行/无PoC")
    p.add_argument("--third-party-cve", action="store_true", help="第三方软件通用漏洞")
    p.add_argument("--needs-user-interaction-complex", action="store_true", help="利用条件苛刻/场景复杂/影响有限(降级)")
    return p


def main() -> None:
    args = build_parser().parse_args()
    # 把 user-base 映射到属性名
    args.user_base = args.user_base
    print(json.dumps(grade(args), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
