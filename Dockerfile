FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27.4-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web-builder /src/web/out ./internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tianfa-server ./cmd/server \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tianfa-egressd ./cmd/egressd \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tianfa-dockerproxy ./cmd/dockerproxy

FROM alpine:3.22
RUN addgroup -S tianfa && adduser -S -G tianfa tianfa \
    && apk add --no-cache docker-cli \
    && mkdir -p /var/lib/tianfa /app/skills /run/tianfa-browser \
    && chown -R tianfa:tianfa /var/lib/tianfa /app /run/tianfa-browser
WORKDIR /app
COPY --from=go-builder /out/tianfa-server /usr/local/bin/tianfa-server
COPY --from=go-builder /out/tianfa-egressd /usr/local/bin/tianfa-egressd
COPY --from=go-builder /out/tianfa-dockerproxy /usr/local/bin/tianfa-dockerproxy
USER tianfa
EXPOSE 8080 8081
ENTRYPOINT ["tianfa-server"]


