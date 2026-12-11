set -eu
# Asserts the two things that broke during the CLI migration: ref-based actions
# must work, and the chromedp driver must keep behaving exactly as before.
PROFILE_DIR="${TIANFA_BROWSER_PROFILE_DIR:-/tmp/tianfa-browser}"
mkdir -p /run/tianfa-browser "$PROFILE_DIR"
node "$(dirname "$0")/page.js" >/tmp/page.log 2>&1 &
node "$(dirname "$0")/stub-proxy.js" >/tmp/stub.log 2>&1 &
sleep 1
TOK=$(node -e 'console.log("a".repeat(43))')
TASK=01a241e9-4663-7d2c-8931-1e16e0c15894
fail=0

start() {
  TIANFA_BROWSER_DRIVER=$1 TIANFA_BROWSER_IPC_DIR=/run/tianfa-browser \
    TIANFA_BROWSER_PROFILE_DIR="$PROFILE_DIR" TIANFA_CHROMIUM_PATH=/usr/bin/chromium \
    tianfa-browserd >/tmp/browserd-$1.log 2>&1 &
  echo $!
}
stop() { kill "$1" 2>/dev/null || true; sleep 1; rm -f /run/tianfa-browser/control.sock; }
call() {
  node "$(dirname "$0")/call.js" "{\"task_id\":\"$TASK\",\"url\":\"$2\",\"proxy_token\":\"$TOK\",\"actions\":$1}"
}
check() {
  if [ "$2" = "$3" ]; then printf 'ok   %s\n' "$1"
  else printf 'FAIL %s (want %s, got %s)\n' "$1" "$3" "$2"; fail=1; fi
}

PID=$(start playwright); sleep 3
call '[{"type":"snapshot"}]' http://127.0.0.1:8099/ > /tmp/pw-snap.json
check "playwright: snapshot returns refs" \
  "$(node -e 'const o=require("/tmp/pw-snap.json");console.log((o.items||[]).length>0?"yes":"no")')" "yes"
check "playwright: snapshot carries no raw html" \
  "$(node -e 'const o=require("/tmp/pw-snap.json");console.log((o.html||"").length===0?"yes":"no")')" "yes"
REF=$(node -e 'const o=require("/tmp/pw-snap.json");const i=(o.items||[]).find(x=>x.name==="忘记密码");console.log(i?i.ref:"")')
check "playwright: ref for link found" "$([ -n "$REF" ] && echo yes || echo no)" "yes"
call "[{\"type\":\"click\",\"ref\":\"$REF\"}]" http://127.0.0.1:8099/ > /tmp/pw-click.json
check "playwright: click by ref navigates" \
  "$(node -e 'const o=require("/tmp/pw-click.json");console.log(o.url&&o.url.endsWith("/next")?"yes":"no")')" "yes"
call '[{"type":"click","ref":"e999"}]' http://127.0.0.1:8099/ > /tmp/pw-stale.json
check "playwright: unknown ref rejected with a usable hint" \
  "$(node -e 'const o=require("/tmp/pw-stale.json");console.log((o.error||"").includes("not found in the current page snapshot")?"yes":"no")')" "yes"
call '[{"type":"click","ref":""}]' http://127.0.0.1:8099/ > /tmp/pw-empty.json
check "playwright: empty target rejected" \
  "$(node -e 'const o=require("/tmp/pw-empty.json");console.log((o.error||"").includes("需要 selector 或 ref")?"yes":"no")')" "yes"
stop "$PID"

PID=$(start chromedp); sleep 3
call '[{"type":"snapshot"}]' http://127.0.0.1:8099/ > /tmp/cd-snap.json
check "chromedp: snapshot still returns html" \
  "$(node -e 'const o=require("/tmp/cd-snap.json");console.log((o.html||"").length>0?"yes":"no")')" "yes"
stop "$PID"

if [ "$fail" -ne 0 ]; then echo "e2e failed"; exit 1; fi
echo "e2e passed"
