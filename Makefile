# ============================================================================
# raven-go 统一开发命令
#
# 注意：本项目 go.mod 使用 replace 指令依赖同级 ../raven-onnxruntime，
#       本地开发需保证该目录存在（CI 已处理）。
#
# 用法：
#   make lint     # 全量质量门禁（gofmt/build/vet/golangci-lint）
#   make test     # 单元测试（排除 postgres 与 ref/）
#   make build    # 编译全部包
#   make vet      # go vet
#   make check    # 合并前一键门禁（build+vet+test+lint）
#   make test-race          # 并发竞争检测（关键并发包；RACE_ALL=1 全量）
#   make test-integration   # 集成测试（PostgreSQL）
#   make coverage-go        # 覆盖率报告（包集 = make test；输出 coverage.out + 按包汇总）
# ============================================================================

GO ?= go
GOLANGCI ?= golangci-lint

.PHONY: lint test test-race test-integration check check-secrets build vet fmt test-start release coverage-go coverage-report

check-secrets:
	@echo "==> document credential scan"
	@python scripts/check_document_secrets.py

# 全量质量门禁（与 CI lint job 对齐）
lint:
	@echo "==> gofmt"
	@dirty=$$(gofmt -l . 2>/dev/null | grep -v '^\.git' || true); \
	if [ -n "$$dirty" ]; then echo "以下文件未通过 gofmt:"; echo "$$dirty"; exit 1; fi
	@echo "==> go build ./..."
	$(GO) build ./...
	@echo "==> go vet ./..."
	$(GO) vet ./...
	@echo "==> golangci-lint run ./..."
	$(GOLANGCI) run ./...
	@echo "✅ lint 全部通过"

# 单元测试（排除依赖外部 PostgreSQL 的包与 ref/）
test:
	@pkgs=$$($(GO) list ./... | grep -v -e '/internal/store/postgres' -e '/ref/'); \
	$(GO) test -count=1 -shuffle=on $$pkgs

build:
	$(GO) build ./...

vet:
	$(GO) vet ./...

# 并发竞争检测（规范 §17：并发共享字段改动必须跑 race；CI race job 对齐）
# race detector 需要 CGO + gcc（CI Ubuntu runner 自带）；本地 Windows 无 gcc 时 NOT RUN。
# RACE_ALL=1 时扩展到全量包（默认只跑关键并发包，控制时长）。
RACE_PKGS := ./internal/simulation/ ./internal/store/common/ ./internal/pipeline/... ./internal/scenario/ ./internal/channel/ ./internal/api/ ./internal/inference/... ./internal/config/

test-race:
	@if [ "$(RACE_ALL)" = "1" ]; then \
		pkgs=$$($(GO) list ./... | grep -v -e '/internal/store/postgres' -e '/ref/'); \
	else \
		pkgs="$(RACE_PKGS)"; \
	fi; \
	CGO_ENABLED=1 $(GO) test -race -count=1 -shuffle=on $$pkgs

# 集成测试（PostgreSQL；PG_DSN 未设置时由测试内部 skip 并说明未验证路径）
test-integration:
	$(GO) test -count=1 -shuffle=on -v ./internal/store/... ./internal/app/...

# 覆盖率报告（阶段 5 Q5-T00：可重复基线，仅用于发现风险与防回退，不设全局阈值）
# 包集与 make test 完全一致（排除 postgres 契约包与 ref/ 外部模块），保证结果可重复；
# GOCOVERDIR 输出二进制 profile，go tool covdata 支持后续按包/目录聚合（text 输出见 make coverage-report）。
GOCOVER_PKGS = $(shell $(GO) list ./... | grep -v -e '/internal/store/postgres' -e '/ref/')

coverage-go:
	@echo "==> go test -coverprofile（包集 = make test）"
	$(GO) test -count=1 -shuffle=on -coverprofile=coverage.out $(GOCOVER_PKGS)
	@echo "==> 按包覆盖率汇总（最低 25 个包，风险线索）"
	@$(GO) tool cover -func=coverage.out | grep -v '^total:' | sort -k3 -n | head -40
	@awk 'NR>1 && $$1 != "total:" { split($$1, a, ":"); pkg = a[1]; sub(/\/[^\/]*$$/, "", pkg); stmts[pkg] += $$2; if ($$3+0 > 0) cov[pkg] += $$2 } END { for (p in stmts) if (stmts[p] > 0) printf "%5.1f%% %s\n", 100*cov[p]/stmts[p], p }' coverage.out | sort -n | head -25
	@echo "==> 全仓汇总"
	@$(GO) tool cover -func=coverage.out | tail -1
	@echo "✅ 覆盖率报告已生成：coverage.out（go tool cover -html=coverage.out 可视化）"

# Q6-T00 度量底座：语句数加权聚合 + 低覆盖文件清单（doc/develop/coverage-lowlist-go.md）
coverage-report: coverage-go
	@echo "==> 语句数加权聚合（口径对齐 doc/develop/TDD质量改进方案.md §5.6）"
	@python scripts/coverage_report.py --profile coverage.out --out doc/develop/coverage-lowlist-go.md

# 合并前一键门禁（build + vet + test + lint）
check: check-secrets build vet test lint
	@echo "✅ make check 全部通过"

# ============================================================================
# Q6-T09 阶段 6 合并前门禁扩展：本仓门禁 + 双仓全量 + 跨仓契约脚本。
#
# 背景：阶段 6 起测试范围跨 raven-go / raven-console 两仓（前后端契约互为
# Oracle），仅跑本仓 check 不足以拦截跨仓回归；跨仓 data-key 契约脚本原为
# CI contract job 专属，本地门禁化后每次合并前均可验证。race 维持 CI 口径
# （本机 Windows 无 CGO 时 NOT RUN；RACE_ALL=1 make test-race 可显式全量）。
# CI 接入（coverage/e2e artifact 上传）维持「暂缓」标记，待用户恢复 CI 工作。
# ============================================================================
CONSOLE_DIR := ../raven-console

# 前端门禁：tsc（类型）+ vitest 全量 + build + eslint（console 无 make，直连 npm scripts）
check-console:
	@echo "==> [console] tsc --noEmit"
	cd $(CONSOLE_DIR) && npx tsc --noEmit -p tsconfig.app.json
	@echo "==> [console] vitest run"
	cd $(CONSOLE_DIR) && npm test
	@echo "==> [console] vite build"
	cd $(CONSOLE_DIR) && npm run build
	@echo "==> [console] eslint"
	cd $(CONSOLE_DIR) && npm run lint
	@echo "✅ console 门禁全部通过"

# 跨仓契约：video data_key 双仓 JSON 一致性（CI contract job 同款命令）
check-contract:
	@echo "==> 跨仓 video data_key 契约校验"
	python scripts/check_video_data_key_contract.py contracts/video-data-key-contract.json $(CONSOLE_DIR)/contracts/video-data-key-contract.json

# 阶段 6 合并前一键门禁 = make check + 前端门禁 + 跨仓契约
# （用法：make check-q6；race 变更另跑 make test-race，PG 变更另跑 make test-integration）
check-q6: check check-console check-contract
	@echo "✅ make check-q6 阶段 6 合并前门禁全部通过（Go + console + 跨仓契约）"

# 启动脚本冒烟测试（start.sh/start.ps1 行为验证，与 CI start-smoke job 对齐）
test-start:
	@bash scripts/test-start.sh

# gofmt 自动格式化全部 .go 文件
fmt:
	@find . -name '*.go' -not -path './.git/*' -print0 | xargs -0 gofmt -w
	@echo "✅ gofmt -w done"

# 发版构建（调用 scripts/build.sh，产物输出到 workspace 根目录 dist/）
# 用法：make release            # 版本取当前时间
#       make release VERSION=1.2.3
release:
	@bash scripts/build.sh $(VERSION)
