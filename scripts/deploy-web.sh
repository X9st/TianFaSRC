#!/usr/bin/env bash
# 构建前端 → 同步嵌入产物 → 编译服务端 → 重建本地预览容器
#
# 用法：bash scripts/deploy-web.sh
# 环境：需要 docker、go；前端依赖已安装在 web/node_modules
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT_WIN="$ROOT"
if command -v cygpath >/dev/null 2>&1; then
  ROOT_WIN="$(cygpath -m "$ROOT")"
fi
cd "$ROOT"

# Keep buildx state out of ~/.docker in sandboxed/CI environments.
export BUILDX_CONFIG="${BUILDX_CONFIG:-/tmp/buildx-config}"

PORT="${TIANFA_HOST_PORT:-18080}"

echo "==> next build"
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    MSYS_NO_PATHCONV=1 docker run --rm -v "$ROOT_WIN/web:/app" -w /app node:22-alpine \
      node node_modules/next/dist/bin/next build
    ;;
  *)
    if [ -d web/node_modules ]; then
      (cd web && CODEBUDDY_SAFE_DELETE_ENABLED=0 npm run build)
    else
      docker run --rm -v "$ROOT_WIN/web:/app" -w /app node:22-alpine \
        node node_modules/next/dist/bin/next build
    fi
    ;;
esac

echo "==> sync internal/webui/dist"
if [ -d internal/webui/dist ]; then
  mv internal/webui/dist "/tmp/tianfa-dist-$(date +%s)"
fi
mkdir -p internal/webui/dist
cp -r web/out/. internal/webui/dist/

echo "==> build server (linux/amd64)"
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
  -o build/tianfa-server-linux ./cmd/server
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
  -o build/tianfa-egressd-linux ./cmd/egressd

echo "==> docker image"
docker build -q -f build/Dockerfile.app -t tianfa-preview-app:latest . >/dev/null

echo "==> restart preview"
TIANFA_HOST_PORT="$PORT" docker compose -p tianfa-preview \
  -f compose.yaml -f compose.lab.yaml up -d --no-deps --no-build --force-recreate app

sleep 2
curl --noproxy '*' -s -o /dev/null -w "preview /task/ => %{http_code}\n" "http://127.0.0.1:${PORT}/task/"
