// Stand-in for the app's recordproxy: accepts absolute-form proxy requests on a
// unix socket and forwards them. Lets browserd run end-to-end without the app.
const http = require("http");
const fs = require("fs");
const path = "/run/tianfa-browser/proxy.sock";
try { fs.unlinkSync(path); } catch {}
const server = http.createServer((req, res) => {
  let target;
  try { target = new URL(req.url); } catch { res.writeHead(400); return res.end(); }
  const headers = { ...req.headers };
  delete headers["proxy-authorization"];
  const upstream = http.request(
    { host: target.hostname, port: target.port || 80, path: target.pathname + target.search, method: req.method, headers },
    (up) => { res.writeHead(up.statusCode, up.headers); up.pipe(res); },
  );
  upstream.on("error", (e) => { res.writeHead(502); res.end(String(e)); });
  req.pipe(upstream);
});
server.listen(path, () => console.log("stub proxy up"));
