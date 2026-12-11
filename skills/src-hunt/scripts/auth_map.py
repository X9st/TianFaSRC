#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
auth_map.py — Spring/Java 白盒鉴权地图扫描（MVP，启发式正则版）

定位：references/whitebox-auth-first.md §一 的自动化辅助。
产出：未授权候选路由清单（auth_map.md）——无鉴权注解的路由 × 命中白名单放行模式的路由。

能力：
  1. 路由提取：@RestController/@Controller + 类级/方法级 @RequestMapping/@GetMapping/...
  2. 鉴权注解识别：@PreAuthorize/@RequiresPermissions/@SaCheckLogin/@Secured/...
  3. 匿名注解识别：@Anonymous/@PassToken/@IgnoreAuth/@PermitAll/...
  4. 白名单提取：permitAll()/anonymous()/excludePathPatterns()/shiro anon/antMatchers
  5. Ant 风格匹配（**/*/?/{var}）+ 三态输出（未授权候选 / 有注解 / 未知）

限制（人工复核点）：
  - 正则启发式，不是语法树：多行注解、常量引用路径（@RequestMapping(Const.PATH)）识别不了
  - 自研 Filter 内部 if 放行逻辑（startsWith 白名单）不在扫描范围 → 仍需人工读 Filter
  - 结论是「候选」，最终以黑盒对照（带/不带 token 各打一发）为准

用法：
  python auth_map.py <源码目录> [--output auth_map.md] [--context-path /api]
"""
from __future__ import annotations

import argparse
import io
import re
import sys
from pathlib import Path
from typing import List, Optional, Tuple

if sys.stdout and sys.stdout.encoding and sys.stdout.encoding.lower() != "utf-8":
    sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding="utf-8", errors="replace")
    sys.stderr = io.TextIOWrapper(sys.stderr.buffer, encoding="utf-8", errors="replace")

# ---------------------------------------------------------------------------
# 注解集合
# ---------------------------------------------------------------------------

CONTROLLER_RE = re.compile(r"@(Rest)?Controller\b")
CLASS_MAPPING_RE = re.compile(
    r'@(RequestMapping)\s*\(\s*(?:value\s*=\s*|path\s*=\s*)?"([^"]*)"')
METHOD_MAPPING_RES = [
    (re.compile(r'@(GetMapping)\s*\(\s*(?:value\s*=\s*|path\s*=\s*)?"([^"]*)"'), "GET"),
    (re.compile(r'@(PostMapping)\s*\(\s*(?:value\s*=\s*|path\s*=\s*)?"([^"]*)"'), "POST"),
    (re.compile(r'@(PutMapping)\s*\(\s*(?:value\s*=\s*|path\s*=\s*)?"([^"]*)"'), "PUT"),
    (re.compile(r'@(DeleteMapping)\s*\(\s*(?:value\s*=\s*|path\s*=\s*)?"([^"]*)"'), "DELETE"),
    (re.compile(r'@(PatchMapping)\s*\(\s*(?:value\s*=\s*|path\s*=\s*)?"([^"]*)"'), "PATCH"),
    # @RequestMapping("/x") 或 @RequestMapping(value="/x", method=...) — 类级/方法级通用
    (re.compile(r'@(RequestMapping)\s*\(\s*(?:value\s*=\s*|path\s*=\s*)?"([^"]*)"'), "ANY"),
]
METHOD_SIG_RE = re.compile(r'^\s*(?:public|protected|private)?[^;={}]*\(')

AUTH_ANNOTATIONS = [
    "PreAuthorize", "PostAuthorize", "Secured", "RolesAllowed",
    "RequiresPermissions", "RequiresRoles", "RequiresAuthentication", "RequiresUser",
    "SaCheckLogin", "SaCheckPermission", "SaCheckRole", "SaMode",
    "RequiresRoles", "Permission", "CheckPermission", "AuthVerify", "NeedLogin",
]
ANON_ANNOTATIONS = [
    "Anonymous", "AllowAnonymous", "PermitAll", "PassToken", "IgnoreAuth",
    "IgnoreLogin", "IgnoreToken", "NotRequireLogin", "NoAuth", "LoginFree", "Pass",
]

# 白名单提取（SecurityConfig / WebMvcConfigurer / shiro / 自研常见写法）
WHITELIST_RES = [
    re.compile(r'(?:antMatchers|mvcMatchers|requestMatchers)\(\s*"([^"]+)"[sS]*\)\s*\.?\s*permitAll'),
    re.compile(r'permitAll\(\)\s*[,)]'),  # 粗标记，路径由上一条抓
    re.compile(r'excludePathPatterns\s*\(\s*(?:\{)?\s*("([^"]+)"[^)]*)\)?'),
    re.compile(r'"([^"]+)"\s*,\s*"anon"'),
    re.compile(r'anon\s*[=,]'),
]
PATH_STR_IN_LINE = re.compile(r'"(/[^"]*)"')

CLASS_NAME_RE = re.compile(r'\b(?:class|interface|enum)\s+(\w+)')
CONFIG_HINT_RE = re.compile(r'permitAll|anonymous\(\)|excludePathPatterns|antMatchers|addInterceptors|ShiroFilter|SecurityFilterChain|WebSecurityConfig|HandlerInterceptor')


# ---------------------------------------------------------------------------
# Ant 风格匹配
# ---------------------------------------------------------------------------

def ant_to_regex(pattern: str) -> re.Pattern:
    out = []
    i = 0
    while i < len(pattern):
        c = pattern[i]
        if pattern.startswith("**/", i):
            out.append("(?:.*/)?")
            i += 3
        elif pattern.startswith("**", i):
            out.append(".*")
            i += 2
        elif c == "*":
            out.append("[^/]*")
            i += 1
        elif c == "?":
            out.append("[^/]")
            i += 1
        elif c == "{":  # {var} 路径变量
            j = pattern.find("}", i)
            out.append("[^/]+")
            i = (j + 1) if j != -1 else i + 1
        else:
            out.append(re.escape(c))
            i += 1
    return re.compile("^" + "".join(out) + "/?$")


def match_whitelist(path: str, patterns: List[Tuple[str, re.Pattern]]) -> Optional[str]:
    for src, rx in patterns:
        if rx.match(path):
            return src
    return None


# ---------------------------------------------------------------------------
# 解析
# ---------------------------------------------------------------------------

class Route:
    __slots__ = ("method", "path", "file", "line", "cls", "func", "auth", "anon", "wl")

    def __init__(self, method, path, file, line, cls, func, auth, anon):
        self.method, self.path, self.file, self.line = method, path, file, line
        self.cls, self.func, self.auth, self.anon = cls, func, auth, anon
        self.wl: Optional[str] = None


def parse_java(path: Path, routes: List[Route], whitelist: List[Tuple[str, re.Pattern]],
               unknown_lines: List[str]) -> None:
    try:
        lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
    except OSError:
        return
    in_controller = False
    class_prefix = ""
    class_name = ""
    pending_auth = False   # 鉴权注解在方法上方累积
    pending_anon = False
    pending_mapping = None  # (method, subpath)
    rel = str(path)

    for idx, line in enumerate(lines, 1):
        stripped = line.strip()

        if CONTROLLER_RE.search(stripped):
            in_controller = True

        m = CLASS_NAME_RE.search(stripped)
        if m and in_controller:
            if not class_name:
                class_name = m.group(1)
            # class 声明行终结类级 @RequestMapping 挂起的 pending，防污染到首个方法
            pending_mapping, pending_auth, pending_anon = None, False, False

        # 类级 mapping（出现于 class 声明前）
        cm = CLASS_MAPPING_RE.search(stripped)
        if cm and in_controller and not class_name:
            class_prefix = cm.group(2)

        # 白名单行（任何文件任何位置）
        if CONFIG_HINT_RE.search(line):
            for sp in PATH_STR_IN_LINE.findall(line):
                if any(kw in line for kw in
                       ("permitAll", "anonymous", "excludePathPatterns", "anon",
                        "addPathPatterns")) or "/**" in sp or sp.endswith("/**"):
                    whitelist.append((f"{path.name}:{idx} {sp}", ant_to_regex(sp)))
            unknown_lines.append(f"{rel}:{idx} {stripped[:160]}")

        if not in_controller:
            continue

        # 鉴权/匿名注解累积（等待最近的方法）
        if any("@" + a in stripped for a in AUTH_ANNOTATIONS):
            pending_auth = True
        if any("@" + a in stripped for a in ANON_ANNOTATIONS):
            pending_anon = True

        for rx, verb in METHOD_MAPPING_RES:
            mm = rx.search(stripped)
            if mm:
                pending_mapping = (verb, mm.group(2) or "")
                break

        # 方法签名行：结算累积状态（行首不是注解即可 —— 参数里的 @RequestBody/@PathVariable 不是行首注解）
        if pending_mapping and METHOD_SIG_RE.match(stripped) and "(" in stripped and not stripped.startswith("@"):
            fm = re.search(r"(\w+)\s*\(", stripped)
            func = fm.group(1) if fm else "?"
            verb, sub = pending_mapping
            full = (class_prefix.rstrip("/") + "/" + sub.lstrip("/")).rstrip("/")
            routes.append(Route(verb, full or "/", rel, idx, class_name or "?", func,
                                pending_auth, pending_anon))
            pending_mapping, pending_auth, pending_anon = None, False, False


# ---------------------------------------------------------------------------
# 主流程
# ---------------------------------------------------------------------------

def main() -> None:
    ap = argparse.ArgumentParser(description="Spring/Java 白盒鉴权地图扫描（MVP）")
    ap.add_argument("src", type=Path, help="Java 源码/反编译根目录")
    ap.add_argument("--output", type=Path, default=None, help="输出 md（默认 <src>/../auth_map.md）")
    ap.add_argument("--context-path", default="", help="应用 context-path 前缀（如 /api）")
    args = ap.parse_args()

    src = args.src.resolve()
    if not src.is_dir():
        print(f"ERROR: 目录不存在: {src}", file=sys.stderr)
        sys.exit(1)
    out = args.output or (src / "auth_map.md")

    routes: List[Route] = []
    whitelist: List[Tuple[str, re.Pattern]] = []
    unknown_lines: List[str] = []
    java_files = sorted(src.rglob("*.java"))
    for jf in java_files:
        parse_java(jf, routes, whitelist, unknown_lines)

    ctx = args.context_path.rstrip("/")
    for r in routes:
        if ctx and not r.path.startswith(ctx):
            r.path = ctx + r.path
        r.wl = match_whitelist(r.path, whitelist)

    # 分类：候选未授权 = 无鉴权注解（或显式匿名注解）
    no_auth = [r for r in routes if not r.auth]
    authed = [r for r in routes if r.auth]
    wl_hit = [r for r in no_auth if r.wl]
    anon_annot = [r for r in routes if r.anon]

    def rows(rs):
        return "\n".join(
            f"| {r.method} | `{r.path}` | {Path(r.file).name}:{r.line} | {r.cls}#{r.func} | {r.wl or ''} |"
            for r in sorted(rs, key=lambda x: x.path))

    md = f"""# 鉴权地图（auth_map.py · 候选，须黑盒对照复核）

- 源码：{src}（{len(java_files)} java 文件）
- 路由总数 {len(routes)}；白名单模式 {len(whitelist)} 条

## ★ 候选未授权（无鉴权注解，共 {len(no_auth)}）—— 白盒审计战场
| Method | Path | 位置 | 方法 | 白名单命中 |
|---|---|---|---|---|
{rows(no_auth) or '| — | — | — | — | — |'}

### 其中命中白名单放行模式（优先级最高，{len(wl_hit)}）
{rows(wl_hit) or '_无_'}

### 显式匿名注解（{len(anon_annot)}）
{rows(anon_annot) or '_无_'}

## 有鉴权注解（{len(authed)}）—— 登录后才有价值，暂缓
{rows(authed) or '_无_'}

## 配置线索（人工复核：自研 Filter 放行逻辑在此，{len(unknown_lines)} 行）
```
{chr(10).join(unknown_lines[:200])}
```

## 复核协议（whitebox-auth-first.md §五）
1. 每条候选未授权路由：黑盒带/不带 token 各打一发对照
2. 多层鉴权叠加：任一层放行即未授权——本表只覆盖注解+常见白名单，自研 Filter 须人工读
"""
    out.write_text(md, encoding="utf-8")
    print(f"[+] 路由 {len(routes)} | 候选未授权 {len(no_auth)}（白名单命中 {len(wl_hit)} / 匿名注解 {len(anon_annot)}）| 有注解 {len(authed)}")
    print(f"[+] 报告: {out}")


if __name__ == "__main__":
    main()
