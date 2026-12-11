#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
持久化通道清理验证脚本

用途：
    测试结束后，验证所有持久化通道已清理。
    仅用于已授权的攻防演练。

使用方法：
    python cleanup_verifier.py --persistence-file persistence_channels.json --target https://target
    python cleanup_verifier.py --persistence-file persistence_channels.json --target https://target --webshell-url https://target/shell.php --webshell-password cmd

输出：
    - 控制台：清理验证结果
    - JSON 文件：清理验证报告
"""
import argparse
import json
import ssl
import time
import urllib.request
import urllib.parse
import urllib.error
from datetime import datetime
import base64


def exec_via_webshell(url, password, cmd, timeout=30):
    """通过 WebShell 执行命令"""
    cmd_b64 = base64.b64encode(cmd.encode('utf-8')).decode('ascii')
    php_code = f'system(base64_decode("{cmd_b64}"));'
    payload = urllib.parse.urlencode({password: php_code})

    headers = {
        'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:149.0) Gecko/20100101 Firefox/149.0',
        'Content-Type': 'application/x-www-form-urlencoded',
    }

    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE

    req = urllib.request.Request(url, data=payload.encode('utf-8'), method='POST', headers=headers)
    t0 = time.time()
    try:
        resp = urllib.request.urlopen(req, context=ctx, timeout=timeout)
        raw = resp.read().decode('utf-8', errors='replace')
        elapsed = time.time() - t0
        return True, raw, elapsed
    except urllib.error.HTTPError as e:
        raw = e.read().decode('utf-8', errors='replace') if e.fp else ''
        elapsed = time.time() - t0
        return e.code, raw, elapsed
    except Exception as e:
        elapsed = time.time() - t0
        return -1, str(e), elapsed


def http_get(url, timeout=10):
    """HTTP GET 请求"""
    headers = {
        'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:149.0) Gecko/20100101 Firefox/149.0',
    }
    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE

    req = urllib.request.Request(url, method='GET', headers=headers)
    try:
        resp = urllib.request.urlopen(req, context=ctx, timeout=timeout)
        return resp.status, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read() if e.fp else b''
    except Exception as e:
        return -1, str(e).encode('utf-8')


def verify_cleanup(channel, target, webshell_url=None, webshell_password=None):
    """验证单个持久化通道是否已清理"""
    channel_type = channel.get('type')
    result = {
        'type': channel_type,
        'path': channel.get('path', ''),
        'url': channel.get('url', ''),
        'cleanup_command': channel.get('cleanup_command', ''),
        'expected_status': 'removed',
        'actual_status': 'unknown',
        'verified': False,
        'evidence': '',
    }

    if channel_type == 'webshell':
        # 验证 WebShell 文件是否已删除
        url = channel.get('url', '')
        if url:
            status, body = http_get(url)
            if status == 404:
                result['actual_status'] = 'removed (404)'
                result['verified'] = True
                result['evidence'] = f'HTTP {status}'
            else:
                result['actual_status'] = f'still accessible (HTTP {status})'
                result['verified'] = False
                result['evidence'] = f'HTTP {status}, body length: {len(body)}'

    elif channel_type == 'ssh_key':
        # 验证 SSH key 是否已删除
        path = channel.get('path', '')
        key_comment = channel.get('key_comment', '')
        if webshell_url and path:
            cmd = f'grep "{key_comment}" {path} 2>/dev/null'
            ok, output, _ = exec_via_webshell(webshell_url, webshell_password, cmd)
            if ok and not output.strip():
                result['actual_status'] = 'removed'
                result['verified'] = True
                result['evidence'] = 'grep 无匹配'
            else:
                result['actual_status'] = 'still present'
                result['verified'] = False
                result['evidence'] = output[:200]

    elif channel_type == 'backdoor_user':
        # 验证后门用户是否已删除
        username = channel.get('username', '')
        if webshell_url and username:
            cmd = f'id {username} 2>/dev/null'
            ok, output, _ = exec_via_webshell(webshell_url, webshell_password, cmd)
            if ok and not output.strip():
                result['actual_status'] = 'removed'
                result['verified'] = True
                result['evidence'] = 'id 命令无输出'
            else:
                result['actual_status'] = 'still exists'
                result['verified'] = False
                result['evidence'] = output[:200]

    elif channel_type == 'cron_task':
        # 验证 cron 文件是否已删除
        path = channel.get('path', '')
        if webshell_url and path:
            cmd = f'ls -la {path} 2>/dev/null'
            ok, output, _ = exec_via_webshell(webshell_url, webshell_password, cmd)
            if ok and not output.strip():
                result['actual_status'] = 'removed'
                result['verified'] = True
                result['evidence'] = '文件不存在'
            else:
                result['actual_status'] = 'still exists'
                result['verified'] = False
                result['evidence'] = output[:200]

    return result


def main():
    parser = argparse.ArgumentParser(description='持久化通道清理验证脚本')
    parser.add_argument('--persistence-file', required=True, help='持久化清单 JSON 文件')
    parser.add_argument('--target', required=True, help='目标 URL')
    parser.add_argument('--webshell-url', help='WebShell URL（用于验证文件系统清理）')
    parser.add_argument('--webshell-password', help='WebShell 密码')
    parser.add_argument('--output', default='cleanup_report.json', help='输出 JSON 文件')
    args = parser.parse_args()

    print('=' * 70)
    print('持久化通道清理验证脚本')
    print('=' * 70)
    print(f'目标: {args.target}')
    print(f'持久化清单: {args.persistence_file}')
    print('=' * 70)
    print()

    # 读取持久化清单
    with open(args.persistence_file, 'r', encoding='utf-8') as f:
        data = json.load(f)

    channels = data.get('persistence_channels', [])
    print(f'[*] 共 {len(channels)} 个持久化通道需要验证')
    print()

    # 逐个验证
    results = []
    for i, channel in enumerate(channels, 1):
        print(f'[{i}/{len(channels)}] 验证 {channel.get("type", "unknown")}: {channel.get("path", channel.get("url", ""))}')
        result = verify_cleanup(channel, args.target, args.webshell_url, args.webshell_password)
        results.append(result)

        status = '✓ CLEANED' if result['verified'] else '🚨 NOT CLEANED'
        print(f'  → {status}')
        print(f'  → 期望: {result["expected_status"]}')
        print(f'  → 实际: {result["actual_status"]}')
        if result['evidence']:
            print(f'  → 证据: {result["evidence"]}')
        print()

    # 统计
    cleaned = sum(1 for r in results if r['verified'])
    not_cleaned = len(results) - cleaned

    print('=' * 70)
    print(f'验证完成: {len(results)} 项, 已清理: {cleaned} 项, 未清理: {not_cleaned} 项')
    print('=' * 70)

    if not_cleaned > 0:
        print('\n🚨 以下持久化通道未清理，需要手动处理:')
        for r in results:
            if not r['verified']:
                print(f'  [{r["type"]}] {r["path"] or r["url"]}')
                print(f'    清理命令: {r["cleanup_command"]}')

    # 保存报告
    report = {
        'target': args.target,
        'timestamp': datetime.now().isoformat(),
        'summary': {
            'total_channels': len(results),
            'cleaned': cleaned,
            'not_cleaned': not_cleaned,
            'all_cleaned': not_cleaned == 0,
        },
        'channels': results,
    }

    with open(args.output, 'w', encoding='utf-8') as f:
        json.dump(report, f, ensure_ascii=False, indent=2)

    print(f'\n报告已保存到: {args.output}')

    if not_cleaned > 0:
        print('\n⚠️  存在未清理的持久化通道，请手动清理后重新运行本脚本验证。')
        exit(1)
    else:
        print('\n✅ 所有持久化通道已清理完毕。')


if __name__ == '__main__':
    main()
