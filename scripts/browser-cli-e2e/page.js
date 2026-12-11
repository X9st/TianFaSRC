require("http").createServer((q, s) => {
  s.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
  s.end(`<!doctype html><html><head><title>接管测试页</title></head><body>
  <h1>登录</h1><form><input name="email" placeholder="邮箱"><input name="pass" type="password" placeholder="密码">
  <button type="submit">登录</button></form><a href="/next">忘记密码</a></body></html>`);
}).listen(8099);
