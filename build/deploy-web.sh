#!/usr/bin/env bash
# 构建前端 → 同步嵌入产物 → 编译服务端 → 重建本地预览容器
set -euo pipefail

ROOT="F:/LiYaZhou/TianFaSRC"
cd "$ROOT"

echo "==> next build (linux container)"
MSYS_NO_PATHCONV=1 docker run --rm -v "$ROOT/web:/app" -w /app node:22-alpine \
  node node_modules/next/dist/bin/next build

echo "==> sync internal/webui/dist"
rm -rf internal/webui/dist
mkdir -p internal/webui/dist
cp -r web/out/. internal/webui/dist/

echo "==> build server (linux/amd64)"
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
  -o build/tianfa-server-linux ./cmd/server

echo "==> docker image"
docker build -q -f build/Dockerfile.app -t tianfa-preview-app:latest . >/dev/null

echo "==> restart preview"
TIANFA_HOST_PORT=18080 docker compose -p tianfa-preview \
  -f compose.yaml -f compose.lab.yaml up -d --no-deps --no-build --force-recreate app

sleep 2
curl --noproxy '*' -s -o /dev/null -w "preview /task/ => %{http_code}\n" http://127.0.0.1:18080/task/
