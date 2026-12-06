# 本地开发缺省值只放在这里（infra 层）。Go 代码零 DSN 字面量；
# 跨环境使用时直接 export LEDGER_DSN / LEDGER_APP_DSN 覆盖即可。
DB_PORT        ?= 5433
LEDGER_DSN     ?= postgres://postgres:postgres@127.0.0.1:5433/ledger
LEDGER_APP_DSN ?= postgres://ledger_app:app_local_dev@127.0.0.1:5433/ledger

.PHONY: db-up db-down test verify verify-gates build smoke mcp-install mcp-verify smoke-mcp fe-install fe-verify smoke-fe cli-verify fixtures-check deploy-check

build: ## 构建 Go 服务（MCP 已改为独立 Python 工程，见 mcp/aipmp）
	go build ./...

mcp-install: ## 安装 MCP Python 依赖（uv 锁文件）
	uv sync --project mcp/aipmp

mcp-verify: ## MCP 质量门：ruff + pytest（工具→HTTP 契约）
	cd mcp/aipmp && uv run ruff check . && uv run pytest -q

smoke: ## 真实进程端到端冒烟（connectord→signald→actiond→semanticd→dashboardd）
	scripts/smoke.sh

smoke-mcp: ## MCP 真实链路冒烟（平台网关 → FastMCP stdio → 工具结果同参一致）
	scripts/smoke-mcp.sh

db-up: ## 启动 PostgreSQL 并等待就绪
	docker compose up -d
	@until docker exec ledger-db pg_isready -U postgres -d ledger >/dev/null 2>&1; do sleep 1; done
	@echo "postgres ready on 127.0.0.1:$(DB_PORT)"

db-down: ## 停止并移除容器（卷保留）
	docker compose down

test: ## 运行全部测试（DSN 自动注入）
	LEDGER_DSN='$(LEDGER_DSN)' LEDGER_APP_DSN='$(LEDGER_APP_DSN)' go test ./...

verify: ## 质量门三件套：build + vet + test
	go build ./...
	go vet ./...
	LEDGER_DSN='$(LEDGER_DSN)' LEDGER_APP_DSN='$(LEDGER_APP_DSN)' go test ./...

verify-gates: ## 7 条硬 gate 判定（只读；PASS/PARTIAL/BLOCKED 如实输出）
	scripts/verify-gates.sh

fe-install: ## 安装前端依赖（npm；pnpm symlinkAllModules 本机异常，见 docs/automation-context.md）
	cd frontend && npm install

fe-verify: ## 前端质量门：vue-tsc 类型检查 + vite 构建
	cd frontend && npm run build

smoke-fe: ## 前端分离冒烟：Vite dev proxy → dashboardd 网关全链路断言（需先 make db-up）
	scripts/smoke-fe.sh

cli-verify: ## 查询 CLI 契约：与 HTTP 同参一致、无凭证非零退出
	go test ./cmd/aipmctl/...

fixtures-check: ## fixture 校准：矛盾/冲突/越权样本仍在，防止机制通过但指标失真
	scripts/calibrate-fixtures.sh

deploy-check: ## 部署形态配置校验：缺 IdP/对象锁等配置直接 fail-fast
	go run ./cmd/deploycheck
