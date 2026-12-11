# FOFA资产搜索工具

[English Version](#english-version)

## 功能特性
- FOFA资产信息检索
- 多条件组合查询（域名/IP/端口/网页内容等）
- 安全风险评估建议
- 批量结果格式化输出
- `query` 原样语法（`cert.subject` / `server` / `header` / `!=` / `||`）
- `page` / `size` 翻页；`fields` 自定义返回字段
- `status_code` 默认空，不把 401/403/登录墙筛掉

## 安全约定（2026-11-20）

- 本目录**不得**出现明文邮箱 / Key。`.env`、`fofa_dual.ps1`、`fofa_accounts.md` 只留模板。
- 凭据放 MCP 配置的 `[mcp_servers.fofa] env` 或本机环境变量；私密台账放 `~/.config/fofa/`（0600），不要放进分享包。
- 已写进分享包的 Key 视为泄露，先轮换再删除。
- MCP 不可用时用同目录 `fofa_cli.py`，参数与 `get_alerts` 同名。

## 新参数示例

```bash
# MCP 不可用时的 CLI 兜底
uv run --directory mcp-servers/fofa_MCP python fofa_cli.py \
  --query 'domain="example.com" && status_code!=403' \
  --page 1 --size 100 --fields host,ip,port,title,server

# 只看 200 时才显式传；默认不筛状态码
uv run --directory mcp-servers/fofa_MCP python fofa_cli.py \
  --domain example.com --status-code 200
```

## 技术栈
- Python 3.12
- FastAPI框架
- httpx异步HTTP客户端
- FOFA官方API

## 安装指南
```bash
#下载好uv
# 使用pipx安装（推荐隔离环境）
pip install uv

# 验证安装
uv --version
#拉取代码
git clone https://github.com/hnking-star/fofa_MCP.git

#cuersor或者其他clint配置mcpServers
"mcpServers": {
    "fofa-mcp-server": {
      "command": "uv",
      "args": [
        "run",
        "--active",
        "F:\\ai\\mcp\\fofamcp\\fofa\\fofa.py"
      ]
    }
}

配置key
![image](https://github.com/user-attachments/assets/0e5a01a9-06bb-436f-810a-84314121df06)


```

## 本机安装（macOS / Claude Code）

```bash
# 安装依赖（会创建 .venv）
uv sync --directory mcp-servers/fofa_MCP

# 项目根已生成 .mcp.json（只含 fofa）；换机器时复制 .mcp.json.example 并替换 {{PROJECT_ROOT}}
# Playwright 若已有配置不必覆盖；需要本项目双槽浏览器时按 example 的 playwright 块添加
# 然后重启 Claude Code，/mcp 里应能看到 fofa
```

## 使用示例
```python
![image](https://github.com/user-attachments/assets/b8fdccc5-6d0e-4573-add4-4f6707903b7c)

from fofa import get_alerts

# 基本查询
results = await get_alerts(domain="example.com")

# 组合查询
results = await get_alerts(
    ip="192.168.1.1",
    port="80,443",
    body="Apache Tomcat"
)
```

## 安全警告
1. API密钥需妥善保管
2. 遵守FOFA API使用条款
3. 禁止进行未授权扫描
4. 建议配置请求频率限制
5. 一旦 Key 进入分享包 / 对话 / 截图，立即到 FOFA 控制台轮换；不要只删文件

## 开源协议
[MIT License](LICENSE)

---

<a name="english-version"></a>
# FOFA Asset Search Tool

## Features
- FOFA asset information retrieval
- Multi-condition combined query
- Security risk assessment
- Batch result formatting

## Tech Stack
- Python 3.12
- FastAPI Framework
- httpx Async Client
- FOFA Official API

## Installation
```bash
# Create virtual environment
python -m venv .venv

# Activate environment
.venv\Scripts\activate

# Install dependencies
pip install -r requirements.txt
```

## Usage Example
```python
from fofa import get_alerts

# Basic query
results = await get_alerts(domain="example.com")

# Advanced query
results = await get_alerts(
    ip="192.168.1.1",
    port="80,443",
    body="Apache Tomcat"
)
```

## Security Notice
1. Keep API keys secure
2. Comply with FOFA API terms
3. Unauthorized scanning prohibited
4. Recommended request rate limiting

## License
[MIT License](LICENSE)
