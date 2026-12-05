# 本地开发缺省值只放在这里（infra 层）。Go 代码零 DSN 字面量；
# 跨环境使用时直接 export LEDGER_DSN / LEDGER_APP_DSN 覆盖即可。
DB_PORT        ?= 5433
LEDGER_DSN     ?= postgres://postgres:postgres@127.0.0.1:5433/ledger
LEDGER_APP_DSN ?= postgres://ledger_app:app_local_dev@127.0.0.1:5433/ledger

.PHONY: db-up db-down test verify build smoke fe-install fe-verify smoke-fe

build: ## 构建全部包（含 cmd 六服务）
	go build ./...

smoke: ## 真实进程端到端冒烟（connectord→signald→actiond→semanticd→dashboardd）
	scripts/smoke.sh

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

fe-install: ## 安装前端依赖（npm；pnpm symlinkAllModules 本机异常，见 docs/automation-context.md）
	cd frontend && npm install

fe-verify: ## 前端质量门：vue-tsc 类型检查 + vite 构建
	cd frontend && npm run build

smoke-fe: ## 前端分离冒烟：Vite dev proxy → dashboardd 网关全链路断言（需先 make db-up）
	scripts/smoke-fe.sh
