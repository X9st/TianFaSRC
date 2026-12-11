# 客户端审计检查清单

> **用途**：客户端漏洞挖掘的覆盖度检查。AI 按需查阅，不是强制执行清单。
> **触发时机**：用户说"做客户端覆盖检查" / 客户端审计结束写报告前。
> **与主流程关系**：本清单是客户端模式的补充，不替代 SKILL.md 的铁律和七问门。

---

## 一、架构识别清单

### 1.1 框架识别

- [ ] 确认应用框架（Electron / CEF / NW.js / WebView2 / Tauri / WebKitGTK）
- [ ] 获取 Bundle ID 和版本号
- [ ] 获取 CEF/Chromium 版本（User-Agent）
- [ ] 确认测试平台（macOS / Windows / Linux）

### 1.2 文件定位

- [ ] 定位前端 JS 文件（Resources/jsfile/ 或 app.asar）
- [ ] 定位 HTML 文件（渲染页面入口）
- [ ] 定位原生桥库（.dylib / .dll / .so）
- [ ] 定位配置文件路径（用户目录下）
- [ ] Electron：解包 app.asar，找到 main.js / preload.js / package.json

---

## 二、前端静态分析清单

### 2.1 危险 sink

- [ ] 搜索 `dangerouslySetInnerHTML`
- [ ] 搜索 `innerHTML`
- [ ] 搜索 `eval(` / `new Function(`
- [ ] 搜索 `document.write(`
- [ ] 搜索 `setTimeout(string)` / `setInterval(string)`
- [ ] 搜索 `insertAdjacentHTML`
- [ ] 搜索 `setAttribute('on*')`
- [ ] 搜索 `outerHTML`
- [ ] 搜索 `srcdoc`（iframe）
- [ ] 搜索 `location.href =` / `location.assign(`

### 2.2 过滤函数

- [ ] 找到每个 sink 前的过滤函数
- [ ] 分析过滤覆盖范围（大小写 / 标签 / 属性 / 事件）
- [ ] 测试最小 payload 集绕过
- [ ] 检查是否循环删除（`<scr<script>ipt>`）
- [ ] 检查是否解析 HTML（畸形标签）
- [ ] 检查 DOMPurify 配置（ALLOW_TAGS / ALLOW_ATTR）

### 2.3 原生桥

- [ ] 搜索 `FrameApi` / `ipcRenderer` / `cefQuery` / `chrome.send`
- [ ] 搜索 `webkit.messageHandlers` / `chrome.webview`
- [ ] 搜索 `window.*Bridge` / `window.native`
- [ ] 枚举所有桥命令
- [ ] 分析每个命令的权限级别（文件执行 > 文件写入 > 文件读取 > 网络 > 通知）
- [ ] 检查权限校验（origin / 用户手势 / 命令白名单）
- [ ] `strings` 搜索原生库中的桥命令字符串
- [ ] 反汇编确认关键命令的实现逻辑

### 2.4 协议入口

- [ ] 搜索 `createMessage` / `sendMessage` / `session.send`
- [ ] 搜索 `WebSocket` / `socket.send`
- [ ] 搜索 `postMessage` / `addEventListener('message'`
- [ ] 搜索文件解析入口（`readAsText` / `readAsArrayBuffer`）
- [ ] 搜索 URL 参数入口（`URLSearchParams` / `location.search`）
- [ ] 搜索 deep link / URL scheme 处理
- [ ] 分析消息类型 → 渲染分支映射
- [ ] 分析 nativeId → 组件路由映射
- [ ] 分析字段 → sink 对应关系

---

## 三、动态调试清单

### 3.1 远程调试

- [ ] 尝试 `--remote-debugging-port=9222` 启动参数
- [ ] Chrome 访问 `http://127.0.0.1:9222`
- [ ] 选择正确的渲染进程（不是主进程）
- [ ] Console 探查 `window` 对象
- [ ] Console 探查 `location.href`
- [ ] Console 探查 `navigator.userAgent`

### 3.2 WS 桥（远程调试失效时）

- [ ] 备份原始 HTML（SHA-256 校验）
- [ ] 生成 WS 桥代码
- [ ] 注入到 HTML（在 index.js 后）
- [ ] 重启客户端
- [ ] 验证 WS 桥连接成功
- [ ] 测试执行简单 JS 表达式

### 3.3 Frida Hook（可选）

- [ ] Hook 过滤函数看输入输出
- [ ] Hook 桥调用看命令和数据
- [ ] Hook 消息发送看协议结构
- [ ] Hook eval 看动态执行

---

## 四、漏洞链构造清单

### 4.1 链完整性

- [ ] 找到至少一个可绕过的 sink
- [ ] 找到至少一个高权限桥命令
- [ ] 找到至少一个协议入口把 payload 送进 sink
- [ ] 构造完整 PoC（payload + 消息结构 + 发送逻辑）
- [ ] 单环境自触发验证

### 4.2 双环境验证

- [ ] 受害端：登录目标账号
- [ ] 受害端：打开目标会话
- [ ] 受害端：确认 Calculator 基线空
- [ ] 受害端：开始录屏
- [ ] 发送端：通过 WS 桥执行 PoC
- [ ] 受害端：不点击消息
- [ ] 受害端：Calculator 自动启动
- [ ] 受害端：`pgrep` 确认 PID

### 4.3 三重判据

- [ ] ACK / UUID / MID（消息已被服务端接受）
- [ ] DOM marker（onerror 已执行 JS）
- [ ] Calculator PID（JS 已跨越到原生桥）

### 4.4 存储型重新渲染

- [ ] 关闭 Calculator
- [ ] 切换到其他会话
- [ ] 再次进入含恶意消息的会话
- [ ] Calculator 再次启动（历史消息重新渲染触发）

---

## 五、平台覆盖清单

### 5.1 macOS

- [ ] Calculator 路径：`/System/Applications/Calculator.app`
- [ ] 启动命令：`open -a Calculator`
- [ ] 进程检查：`pgrep -fal Calculator`
- [ ] 应用目录：`/Applications/<App>.app/Contents/`
- [ ] 原生库：`.dylib`
- [ ] 用户配置：`~/Library/Application Support/<App>/`

### 5.2 Windows

- [ ] Calculator 路径：`C:\Windows\System32\calc.exe`
- [ ] 启动命令：`Start-Process calc.exe`
- [ ] 进程检查：`Get-Process calc`
- [ ] 应用目录：`C:\Program Files\<App>\`
- [ ] 原生库：`.dll`
- [ ] 用户配置：`%APPDATA%\<App>\`

---

## 六、报告与清理清单

### 6.1 报告必备

- [ ] 漏洞摘要（链式描述）
- [ ] 基本信息（客户端、版本、Bundle ID、框架、平台）
- [ ] 影响版本与文件（应用目录、前端文件、原生库路径）
- [ ] 漏洞根因（sink + 过滤弱点 + 桥分析 + 利用链）
- [ ] 动态证据（单聊 + 群聊）
- [ ] 复现步骤（含截图节点）
- [ ] 最小 PoC
- [ ] 安全影响
- [ ] 修复建议
- [ ] 测试清理

### 6.2 证据要求

- [ ] 静态证据：过滤函数代码、sink 代码、桥命令代码
- [ ] 动态证据：ACK/UUID/MID、DOM marker、Calculator PID
- [ ] 截图节点：版本信息、目标校验、发送结果、受害端 0click
- [ ] PoC：可重现的 JS 代码

### 6.3 清理验证

- [ ] 恢复原始 HTML（SHA-256 校验一致）
- [ ] 重启客户端清除内存桥
- [ ] 关闭 Calculator
- [ ] 删除临时 PoC 文件
- [ ] 清理测试消息（撤回/删除）
- [ ] 验证清理完成

---

## 七、常见遗漏检查

### 7.1 容易漏的 sink

- [ ] 检查 `setTimeout` / `setInterval` 的字符串参数
- [ ] 检查 `location.href = userInput`（javascript: 协议）
- [ ] 检查 `setAttribute('onclick', userInput)` 等事件绑定
- [ ] 检查 iframe `srcdoc` 属性
- [ ] 检查 `outerHTML` 赋值
- [ ] 检查 Web Worker 的 `importScripts(userInput)`

### 7.2 容易漏的桥

- [ ] 检查 `window.postMessage` 到原生的桥接
- [ ] 检查 `window.open` 是否触发原生处理
- [ ] 检查自定义 URL scheme（`myapp://`）
- [ ] 检查文件下载是否触发原生处理
- [ ] 检查剪贴板操作是否触发原生处理
- [ ] 检查拖放操作是否触发原生处理

### 7.3 容易漏的入口

- [ ] 检查文件名是否进 sink（上传/下载文件名渲染）
- [ ] 检查错误消息是否进 sink
- [ ] 检查通知内容是否进 sink
- [ ] 检查搜索高亮是否进 sink
- [ ] 检查用户昵称/头像是否进 sink
- [ ] 检查消息引用/转发是否进 sink
- [ ] 检查历史消息搜索结果是否进 sink

### 7.4 容易漏的绕过

- [ ] 检查 Unicode 编码变体（全角字符、组合字符）
- [ ] 检查 HTML 实体编码（`&#x6a;` → `j`）
- [ ] 检查 base64 解码后进 sink
- [ ] 检查 JSON 解析后进 sink
- [ ] 检查模板字符串（`` `${userInput}` ``）进 sink
- [ ] 检查正则替换后的二次渲染
