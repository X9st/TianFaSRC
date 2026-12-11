const http = require("http");
const body = process.argv[2];
const req = http.request(
  { socketPath: "/run/tianfa-browser/control.sock", path: "/run", method: "POST", headers: { "Content-Type": "application/json" } },
  (res) => { let d = ""; res.on("data", (c) => (d += c)); res.on("end", () => console.log(d)); },
);
req.on("error", (e) => console.log("ERR", e.message));
req.end(body);
