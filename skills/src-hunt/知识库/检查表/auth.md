# 覆盖检查：认证与权限（阶段二按需加载）

> 仅在用户要求"做覆盖检查"时读取。阶段一不加载。

## 认证绕过

- [ ] 删除 Token/Cookie 后是否仍可访问
- [ ] 篡改 Token 中的 role/userId 字段（JWT）
- [ ] JWT 算法混淆：alg=none / RS256→HS256
- [ ] 默认/弱口令：admin/admin / test/test / 123456
- [ ] 注册功能：是否可注册管理员/高权限角色
- [ ] 找回密码：短信验证码是否可爆破/绕过
- [ ] OAuth/SSO：回调 URL 是否校验 / state 是否验证
- [ ] 多因素认证绕过

## 越权

- [ ] 水平越权：替换 userId/phone/email → 访问他人数据
- [ ] 垂直越权：低权限用户访问高权限接口
- [ ] IDOR 三要素验证（参见 SKILL.md IDOR 三要素）
- [ ] Producer-Consumer 链：list 泄露 ID → detail 消费
- [ ] API 版本差异：/api/v1/user → /api/v2/user 权限是否不同
- [ ] HTTP 方法差异：GET 无权限 → POST 有权限

## Session/Token

- [ ] Session 固定
- [ ] Token 过期时间是否合理
- [ ] Token 是否可预测
- [ ] 同一 Token 多设备复用
- [ ] 退出后 Token 是否失效

## 权限模型

- [ ] RBAC：角色是否可被篡改
- [ ] ABAC：属性是否可被伪造
- [ ] 功能级：按钮/菜单是否可绕过前端隐藏
- [ ] 数据级：行级/列级权限是否后端强制
