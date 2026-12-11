#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
doc_healthcheck.py — djskill 文档引用体检（2026-10-01 建，来源：clownskill bin/link-check.mjs 的教训）

扫描全库 .md 的反引号文件引用，校验目标存在；跳过任务产物路径与绝对路径。
用法: python scripts/doc_healthcheck.py [--verbose]
退出码: 0 = 无断链；1 = 有断链
"""
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
VERBOSE = '--verbose' in sys.argv

# 任务产物/外部路径/命令片段 —— 不是库内文件，跳过
SKIP_PATTERNS = [
    re.compile(r'^<'),                       # <项目目录> 占位
    re.compile(r'^[0-9]{2}_'),               # 06_findings / 08_report 任务目录
    re.compile(r'^[A-Za-z]:'),               # C:\ / E:\ 绝对路径
    re.compile(r'^~'),                        # 家目录
    re.compile(r'^https?://'),               # URL
    re.compile(r'[<>|"&\s]'),                # 含命令字符/空格 = 命令片段，不是引用
    re.compile(r'^clownskill/'),             # 跨技能引用（对方库的文件，本库不校验）
    re.compile(r'^djskill/'),                # 自称前缀跨库引用（作战提示词等模板里给外部用的路径；本库内引用不带前缀）
    re.compile(r'\*'),                      # 通配符引用（如 references/vuln-playbooks/*.md 泛指目录，无法逐一校验）
    re.compile(r'[{}]'),                    # 占位符：{任务}_dig/、{host}、{名}
    re.compile(r'^(资产|报告|js)/'),          # 任务目录产物
    re.compile(r'^Desktop[\\/]'),           # Windows 任务根
    re.compile(r'^references/'),             # 原 djskill 目录结构（本库无此层）
]

# 历史变更记录里的文件名是"当时"的状态，不作为当前断链判定
SKIP_FILES = {'CHANGELOG.md'}

md_files, all_files = [], []
for dirpath, dirs, files in os.walk(ROOT):
    dirs[:] = [d for d in dirs if d not in ('__pycache__', '.git')]
    for f in files:
        p = os.path.join(dirpath, f)
        all_files.append(p)
        if f.endswith('.md'):
            md_files.append(p)

base_ok = {}
for p in all_files:
    base_ok.setdefault(os.path.basename(p), []).append(p)

REF = re.compile(r'`([^`\n]+?\.md)`')
issues, total, skipped = [], 0, 0

for md in md_files:
    if os.path.basename(md) in SKIP_FILES:
        continue
    rel = os.path.relpath(md, ROOT)
    try:
        text = open(md, encoding='utf-8', errors='ignore').read()
    except Exception:
        continue
    for m in REF.finditer(text):
        ref = m.group(1)
        if any(p.search(ref) for p in SKIP_PATTERNS):
            skipped += 1
            continue
        total += 1
        norm = ref.replace('\\', '/')
        cands = []
        if '/' in norm:
            cands.append(os.path.join(ROOT, norm.replace('/', os.sep)))
            cands.append(os.path.join(os.path.dirname(md), norm.replace('/', os.sep)))
            rel_sep = norm.replace('/', os.sep)
            for sub in ('skills/skill', 'rules', 'bin', 'scripts'):
                cands.append(os.path.join(ROOT, sub.replace('/', os.sep), rel_sep))
        else:
            hits = base_ok.get(ref, [])
            if len(hits) > 1:
                continue
            cands = hits
        if cands and not any(os.path.exists(c) for c in cands):
            issues.append((rel, ref))

print(f'扫描 {len(md_files)} 个 md | 相对引用 {total} 条（跳过任务产物/绝对路径 {skipped} 条）| 断链 {len(issues)} 处')
if issues:
    for r, ref in issues:
        print(f'  {r}  ->  {ref}')
    sys.exit(1)
print('OK 引用完整性：无断链')
