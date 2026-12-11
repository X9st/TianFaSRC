# 覆盖检查：资产采集（阶段二按需加载）

> 仅在用户要求"做覆盖检查"时读取。阶段一不加载。

## 前端资产

- [ ] HTML：收集所有 .html 页面 URL
- [ ] JS：收集所有 .js 文件 URL（含动态加载）
- [ ] CSS：检查 CSS 中 @import/url() 里的隐藏路径
- [ ] 图片/字体：检查 alt 属性、data-uri 中的隐藏信息

## API 端点提取

- [ ] 全局搜索 fetch/axios/xmlhttprequest/$.ajax → 提取请求 URL
- [ ] 搜索 baseURL/apiBase/API_BASE → 提取基础路径
- [ ] 搜索 router/routes → 提取前端路由对应的 API
- [ ] 搜索 .map → 下载 SourceMap 并还原
- [ ] 搜索 localStorage/sessionStorage → 提取存储的 token/config
- [ ] 搜索 WebSocket/SockJS/Socket.IO → 提取 WS 端点

## 框架/中间件识别

- [ ] HTML meta 标签、JS 全局变量 → 框架指纹
- [ ] Cookie 名 → 框架推断（JSESSIONID=Java, PHPSESSID=PHP, connect.sid=Node）
- [ ] 响应头 → 中间件推断（X-Powered-By, Server, X-AspNet-Version）
- [ ] 404 页面特征 → 框架推断

## 内容发现

- [ ] 常见路径：/robots.txt /sitemap.xml /.git/ /.svn/ /.env /swagger-ui.html /v2/api-docs /actuator /api-docs /graphql
- [ ] 备份文件：.bak / .old / .zip / .tar.gz / .sql / .dump
- [ ] 管理路径：/admin /manage /console /dashboard /monitor
- [ ] 开发路径：/test /debug /dev /staging /phpinfo.php /info.php
- [ ] 配置路径：/config.js /config.json /app.config /application.yml /bootstrap.yml

## 子域名/关联资产

- [ ] JS 中的其他域名/IP
- [ ] 响应头中的关联域名
- [ ] 同 C 段存活探测（如授权范围允许）
