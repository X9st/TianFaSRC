.PHONY: dev-web dev-server web build test vet race fmt openapi openapi-check backup restore-drill perf-core bench

dev-web:
	cd web && npm run dev

dev-server:
	go run ./cmd/server

web:
	cd web && npm run build
	./scripts/sync-web.sh

build: web
	mkdir -p bin
	go build -trimpath -o bin/tianfa-server ./cmd/server

test:
	go run ./cmd/openapi -check
	python3 -m unittest discover -s scripts -p 'test_*.py'
	go test ./...
	cd web && npm run typecheck

browser-e2e:
	docker build -q -t tianfa-browser-cli -f Dockerfile.browser . && \
	docker run --rm --entrypoint sh -v "$(PWD)/scripts/browser-cli-e2e:/e2e" tianfa-browser-cli /e2e/e2e.sh

vet:
	go vet ./...

race:
	go test -race ./...

openapi:
	go run ./cmd/openapi

openapi-check:
	go run ./cmd/openapi -check

backup:
	./scripts/backup.sh

restore-drill:
	./scripts/restore-drill.sh "$(BACKUP_DIR)"

perf-core:
	@test -n "$$TIANFA_PERF_DATABASE_URL" || { echo 'set TIANFA_PERF_DATABASE_URL to a reference PostgreSQL instance' >&2; exit 1; }
	TIANFA_PERF_ENFORCE=1 go test ./internal/task -run TestPhase7CorePerformance -count=1 -v

# 用 lab/bench 的 12 个用例给一个已跑完的任务打分。
# 用法：make bench TASKS=<task-id> [MIN_RECALL=0.8]
bench:
	@test -n "$(TASKS)" || { echo 'usage: make bench TASKS=<task-id>[,<task-id>]' >&2; exit 1; }
	go run ./cmd/bench -tasks "$(TASKS)" -min-recall $${MIN_RECALL:-0.8}

fmt:
	gofmt -w $$(find cmd internal -name '*.go' -type f)

