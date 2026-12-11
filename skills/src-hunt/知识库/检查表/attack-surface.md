# 覆盖检查：攻击面（阶段二按需加载）

> 仅在用户要求"做覆盖检查"时读取。阶段一不加载。

## 上传功能

- [ ] 文件后缀绕过：.phtml/.php5/.pHp/.jsp/.war/.exe/.svg/.shtml
- [ ] 双后缀：.jpg.php / .php.jpg（Apache 解析）
- [ ] Content-Type 篡改：image/jpeg → 实际 PHP/JSP 内容
- [ ] 路径穿越：../../../WebShell.php
- [ ] 图片马：正常图片 + PHP 代码（exif/尾部追加）
- [ ] 竞争条件：上传后删除前访问
- [ ] 二次渲染绕过（GD/Imagick）
- [ ] 上传路径是否可执行（验证 URL 可访问 + 可执行）

## 反序列化

- [ ] Java：rO0AB（Base64）/ AC ED 00 05（Hex）特征 → ysoserial 链
- [ ] PHP：O:NN:"ClassName" 特征 → 反序列化链
- [ ] Python：pickle/celery 序列化
- [ ] .NET：ViewState / BinaryFormatter / LosFormatter
- [ ] Node：node-serialize / func

## SSRF

- [ ] URL 参数（url/path/redirect/src/img/icon/font/style）
- [ ] Header 注入：X-Forwarded-Host / Host / Referer
- [ ] 协议绕过：file:// / dict:// / gopher:// / 0://
- [ ] 重定向绕过：302 跳转到内网
- [ ] DNS Rebinding / 短链接绕过
- [ ] 云元数据：169.254.169.254/latest/meta-data/

## 框架特定

- [ ] ThinkPHP：_method RCE / invokefunction / captcha 路由
- [ ] Struts2：OGNL 注入 / Content-Type / Action 路径
- [ ] Spring：SpEL / actuator / DevTools / Gateway SpEL
- [ ] Shiro：rememberMe=Cipher → 反序列化 / 默认 Key
- [ ] Fastjson：@type / JNDI / autoType 绕过
- [ ] Log4j：${jndi:ldap:// / ${jndi:rmi://
- [ ] 若依：/prod-api/ / mobile 注册 / SQL 注入
- [ ] ERP 类：WebService 端点（/xxxws/）、云 API（/xxxCloud/）
- [ ] OA 类：老 OA 的 .do 未授权、任意文件读取
