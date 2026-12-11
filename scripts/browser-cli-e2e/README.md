# browserd × playwright-cli 验证

在没有 app 的情况下把 browserd 跑起来，验证「快照 ref / 按 ref 点击 / 旧驱动不回归」。

`stub-proxy.js` 顶替 app 的 recordproxy：接受绝对地址形式的代理请求并转发，让 browserd
的 per-session 代理有地方可去。

```sh
docker build -t tianfa-browser-cli -f Dockerfile.browser .
docker run --rm --entrypoint sh \
  -v "$PWD/scripts/browser-cli-e2e:/scripts/browser-cli-e2e" \
  tianfa-browser-cli /scripts/browser-cli-e2e/e2e.sh
```

`e2e.sh` 依次跑两种驱动：playwright 取快照并点一个 ref，chromedp 取整页 HTML 作回归对照。
`smoke.sh` 是只跑一次 playwright 快照的最小验证。
