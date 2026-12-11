set -e
mkdir -p /run/tianfa-browser /tmp/tianfa-browser
node -e '
const http=require("http");
http.createServer((q,s)=>{
  s.writeHead(200,{"Content-Type":"text/html; charset=utf-8"});
  s.end(`<!doctype html><html><head><title>接管测试页</title></head><body>
  <h1>登录</h1><form><input name="email" placeholder="邮箱"><input name="pass" type="password" placeholder="密码">
  <button type="submit">登录</button></form><a href="/next">忘记密码</a></body></html>`);
}).listen(8099);
' >/tmp/page.log 2>&1 &
node /scripts/browser-cli-e2e/stub-proxy.js >/tmp/stub.log 2>&1 &
sleep 1
TIANFA_BROWSER_DRIVER=playwright TIANFA_BROWSER_IPC_DIR=/run/tianfa-browser \
  TIANFA_BROWSER_PROFILE_DIR=/tmp/tianfa-browser TIANFA_CHROMIUM_PATH=/usr/bin/chromium \
  tianfa-browserd >/tmp/browserd.log 2>&1 &
sleep 3
echo "--- snapshot（playwright）---"
node /scripts/browser-cli-e2e/call.js '{"task_id":"01a241e9-4663-7d2c-8931-1e16e0c15894","url":"http://127.0.0.1:8099/","proxy_token":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","actions":[{"type":"snapshot"}]}' > /tmp/out.json
cat /tmp/out.json | head -c 600; echo
echo "--- browserd 日志尾部 ---"
tail -5 /tmp/browserd.log
