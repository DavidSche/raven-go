# raven-go

基于 Go 的智能视频交互平台（Raven AI Platform 运行时侧）：Go 1.25 + Gin + gocv(OpenCV) + pion/webrtc + pgx/SQLite + zap + Prometheus，通过 `replace` 引用同级 `../raven-onnxruntime` 做 ONNX 推理；配套前端 raven-console。核心能力：视频流接入、YOLO 系列推理、目标跟踪、ROI 规则引擎、WebRTC 低延迟推流、场景驱动编排、场景包/模型包、事件系统与自适应调度。


## 项目工程流程

1. 模糊需求先使用 `interview-me` 澄清。
2. 非小型功能先使用 `spec-driven-development` 输出规格。
3. 质量要求使用 `constraint-driven-development` 写入 `CONSTRAINTS.md`。
4. 多文件改动使用 `incremental-implementation`，保持小步提交。
5. 行为变更使用 `test-driven-development`，先写回归测试。
6. API 变更额外使用 `api-and-interface-design`。
7. UI 变更额外使用 `frontend-ui-engineering`。
8. 合并前使用 `code-review-and-quality` 审查。
9. 涉及用户输入、数据库、外部服务时使用 `security-and-hardening`。
10. 发布前使用 `shipping-and-launch` 输出检查清单。


## Commands
- Install: `go mod download`（注意：本仓库用 `replace github.com/DavidSche/raven-onnxruntime => ../raven-onnxruntime`，本地必须存在该同级目录）
- Dev：`bash scripts/start.sh`（Linux/macOS/Git Bash）或 `powershell -ExecutionPolicy Bypass -File scripts/start.ps1`（Windows）；或 `go run cmd/server/main.go -config ./configs/config.yaml`
- Build: `make build`（`go build ./...`）；生成二进制：`go build -o raven-go ./cmd/server`
- Lint + Typecheck（提交前必跑，与 CI 对齐）: `make lint`（gofmt → `go build` → `go vet` → `golangci-lint run ./...`）；Windows 用 `lint.bat`；`./lint.sh --fix` 自动修复
- Test: `make test`（自动排除 `internal/store/postgres` 与 `ref/`）；单包 `go test ./internal/scenario/`
- 合并前一键门禁: `make check`（build + vet + test + lint）；阶段 6 跨仓门禁: `make check-q6`（= check + 前端四门禁 `check-console`：tsc/vitest/build/eslint + 跨仓契约 `check-contract`；race/PG/e2e 按变更触发，清单见 `doc/develop/test-stability-playbook.md` §5）
- 并发竞争检测（规范 §17 变更必跑）: `make test-race`（关键并发包；`RACE_ALL=1 make test-race` 全量）；需 CGO + gcc（CI Ubuntu runner 自带，本地 Windows 无 gcc 时记录 NOT RUN） - 集成测试（PostgreSQL）: `make test-integration`（需设置 `PG_DSN`；未设置时 PG 测试 skip 并说明未验证路径）
 - 覆盖率报告（阶段 5 Q5-T00）: `make coverage-go`（包集与 `make test` 一致，结果可重复；输出 `coverage.out` + 按包汇总。覆盖率仅用于发现风险与防回退，不设全局阈值、不为覆盖率追高）。语句加权低覆盖清单（阶段 6 Q6-T00）: `make coverage-report`（coverage-go + `scripts/coverage_report.py` 聚合，产出 doc/coverage-lowlist-go.md：关键包阈值对照 + ≥60 语句且 <55% 文件清单；口径为语句数加权，函数平均会虚高不采用）
- 启动脚本冒烟: `make test-start`
- 发版: `make release VERSION=x.y.z`（构建 raven-console → web/ → 后端二进制 + 源码快照 → dist/ + SHA256SUMS）
- 一键安装 pre-commit 门禁钩子: `bash scripts/git-hooks/install.sh`；契约校验：`python scripts/check_video_data_key_contract.py contracts/video-data-key-contract.json ../raven-console/contracts/video-data-key-contract.json`

## Architecture
- 入口：`cmd/`（`server/main.go` 等，只做组装与启动，不含业务逻辑）
- HTTP 层：`internal/api/`（只做参数校验与响应序列化，业务逻辑下沉）
- 核心业务：`internal/channel/`（通道管理）、`internal/inference/`（推理引擎）、`internal/pipeline/`（Pipeline 核心）、`internal/scenario/`（场景编排）、`internal/store/`（持久化，sqlite + postgres 双实现）、`internal/webrtc/`
- 扩展与集成：`internal/pipeline/{core,engine,stages,rules,dsl,spatial}`、`internal/integration/`（Driver）、`internal/notification/`、`internal/simulation/`、`internal/evaluation/`、`internal/app/`
- 公共库：`pkg/`（`types/ utils/ logger/ events/ metrics/ tracker/ scheduler/ profile/ ortlog/ ffmpeg/ errors/`；不作为 internal 反向依赖）
- 前端与契约：`web/`（静态前端 `web/static/`、原生 JS）、`contracts/`（`video-data-key-contract.json`，与 raven-console 交叉校验）、`configs/`（配置模板）
- 数据与模型：`data/`（运行时数据，gitignore）、`models/`（符号链接，不提交）、`scenario_pkg/ scenarios/ scene_packages/`（场景包/资源）
- **不要修改**：`data/`、`logs/`、`models`（symlink）、`vendor/`（若有）、生成文件（`*.pb.go`、`*.js` bundle）、IDE 文件

## Code Conventions
- **编译期约束优先于运行时魔法**：用接口与类型系统在编译期捕获错误，禁止反射、全局扫描、自动装配。
- **依赖方向严格单向**：禁止循环 / 反向依赖。`api / scenario → pipeline 根包 → core / engine / spatial / stages / dsl`；`pkg/` 不依赖 `internal/`；**子包禁止反向 import 根 `pipeline` 包**。
- **注册表驱动扩展**：新 Stage 用 `core.RegisterComponentStage`（`engine.RegisterStageFactory` 已 Deprecated），新 Rule 用 `core.RegisterTemplate`；**禁止**在 `SyncROIRules`/`getEventType`/`getEventPriority`/`ChannelPipeline` 中硬编码 switch/case 判断类型。
- **最小抽象**：不为假设的未来需求制造复杂度，三个相似场景再考虑抽象。
- **文件有归属**：每个文件都有明确包与层级归属，不创建散文件；单文件 ≤ 1000 行、建议 600 行拆分；不新增 `*_compat.go` 纯转发文件，也不把"暂时兼容"逻辑长期留主干。
- doc 注释必须与其修饰的 func/type/const/var 紧邻（中间禁止空行）；不随意改动空行、注释位置、import 顺序、build tag、`//go:` 指令。
- 命名与格式：包/模块规范 + 前缀约定（`stage_*`、`rule_*`、`roi_*`、`dsl_*`）；提交前 `gofmt -s` + `goimports`（local-prefixes `github.com/DavidSche/raven-go`）。
- 热路径性能：禁止字符串拼装查找、重复类型转换、重复 map 复制、反射；参数归一化只在工厂/初始化阶段做；高频对象用对象池（如 `types.AcquireInferenceResult()`），队列大小可配置。
- **并发字段锁归属（规范 §17）**：每个可变字段的**全部读写必须在同一把锁下**（单锁归属），禁止跨锁读写（一处持锁 A 写、另一处持锁 B 读 = 数据竞争，`-race` 可检出）；不可变字段构造后禁止再写（防御性补默认值也要持锁）；锁序严格单向（若 c.mu → ce.mu，则 ce.mu 临界区内绝不取 c.mu）；新增共享可变字段须补并发压力测试并纳入 CI `-race` 门控。审计表与检查清单见 `doc/develop/项目代码编写约束及规范.md` §17，代码侧锚点为 `internal/simulation/engine_cache.go` 的 `cachedEngine` 结构注释。
- **API 契约矩阵（阶段 5 Q5-T01）**：路由表（`internal/api/router.go` registerRoutes）变更时必须同步 `doc/develop/api-contract-matrix.md` 与 `internal/api/route_contract_matrix_test.go`（路由存在性正反向断言 + 匿名 401/admin 403/公开白名单机器校验），漂移即测试失败；新增 P0 mutation endpoint 须补权限拒绝、输入校验、成功副作用三类可失败断言
- **跨仓库契约（raven-go ↔ raven-onnxruntime 引擎生命周期，2026-08 核查）**：raven-go 生产代码**零处直接引用** `OnnxConfig`/`engineState`/`SessionOptions`（全仓 grep 验证）——引擎创建完全经由 `internal/inference/models/*` 工厂（`DefaultXxxConfig()` + `NewXxxEngine()`，内部局部 oc + 复用 onnxruntime 的进程级 engineState 单例）。`Destroy()`（`predictorEngine.Destroy` → session 级，`Manager.UnregisterModel`/`Worker.Stop` 同路径）**只销毁 Session，不销毁单例引擎**——单例 DLL 进程级常驻为 raven-onnxruntime 的有意设计（`OnnxConfig.Destroy()` 只释放 SessionOptions，不碰单例）。单例引擎仅在外部因素（DLL 替换/库重载）下变 stale（`IsAlive()==false`）；raven-onnxruntime 的 stale 前移修复（2026-08）保证该场景下换路径 `New()` 可正常清理重建（修复前会被 M1 误拒绝、甚至复用已销毁引擎），对 raven-go 正常路径是纯增强。引擎级 Predict∥Destroy 并发仍由 EngineCache `ce.mu` 串行化（见 §17）。
- 前端（`web/static/`）以原生 JS/CSS 为主，不默认引入 React/TS；用户可见文案同步维护 `i18n/zh.json` 与 `en.json`。

## Testing
- 框架：标准库 `testing`（`make test` 排除 postgres 与 `ref/`）；注册表初始化用 `pipeline.RegisterBuiltins()`（幂等）。测试策略方法论见 `doc/develop/TDD质量改进方案.md`（基于 `doc/develop/TDD技能提示词模板.md` 领域适配：行为契约 → 安全不变量 → Test Oracle → 测试层级决策 → RED/GREEN/REFACTOR → 风险 Gate）。
- 最低测试门槛：新增 Stage / Rule 至少 1 单测；新注册项至少 1 注册表/构建测试；新 DSL Action 至少 1 正向 + 1 边界；新 API 端点至少 1 Handler 测试。
- **安全行为变更（认证/授权/角色/用户管理）必须补回归测试**：安全不变量清单见 `doc/develop/TDD质量改进方案.md` §3.4（S1-S10），范例见 `internal/api/composite_auth_middleware_test.go` 与 `internal/api/auth_flow_test.go`。
- 推理相关测试可用 mock Engine；集成测试不得依赖外部服务（RTSP / CVAT / Label Studio）。
- 迁移类改动：新增列必须 sqlite + postgres 双份同步且版本连续（`TestMigrationList_VersionsAreSequential`）；`ADD COLUMN` 无 DEFAULT 时扫描端必须用 `sql.Null*`；测试 schema 不得比生产迁移更宽容，必须补存量行 NULL 回归测试。
- 并发共享字段改动：须补并发压力测试（范式：`TestEngineCache_LastUsed_ConcurrentAccess`、`TestEngineCache_CleanupExpired_ZeroValueConcurrent`），并运行 `make test-race`（CI race job 门控）。
- 测试稳定性：不假设执行顺序（`-count=1 -shuffle=on`）；不得依赖其他测试先产生状态（反例：TestMetricsRegistered 曾依赖其他测试写入 Prometheus 样本，shuffle 下随机失败，已修复）；并发等待用显式同步，不用固定 `time.Sleep`。
- **测试稳定性规程（阶段 5 Q5-T07）**：审查清单（禁固定 sleep / skip 绕过 / 永真断言 / 测试间共享状态 / 断言实现细节）、10 次定向 shuffle 验证操作规程、失败诊断分类（A Oracle 错误 / B 基建缺失 / C 生产 Bug / D 真实顺序依赖）与累计台账、可重复反模式扫描命令——见 `doc/develop/test-stability-playbook.md`。P0/P1 任务收口前 10/10 零失败。
- **新增顺序断言测试须预装载**：对「随到随发」的异步组件（调度器/后台 worker 等），先装载全部输入 → `Start()` → 断言；禁止 `Start()` 后写入输入再断言确定输出顺序（每次写入都可能立即触发分发，顺序断言退化为 goroutine 时序耦合——反例：`pkg/scheduler` 优先级测试曾在全仓并发压力下 ~1/30 偶发失败）。收敛类断言（`waitFor`/轮询至终态）不受限。完整判据、边界与扫描命令见 `doc/develop/test-stability-playbook.md` §1 禁止项与 §4。
- **测试评审要求（阶段 5 Q5-T08）**：PR 描述中的测试说明按五要素组织——① Test Strategy（测什么层级、为何此层级）；② Oracle（断言的具体契约值，禁止永真断言）；③ Mutation Thinking（若实现被改坏，哪个断言会红）；④ Risk Gate（安全/并发/迁移类改动对应的风险门控）；⑤ Test Evidence（门禁输出摘要；纯重构引用既有测试）。无行为变更的 PR 可引用已有测试作为证据，不必新增。
- 提交前保证 `make check` 通过；改动 `StageDeps`/`RuleFactoryDeps`、core 接口时跑全量测试。

## Boundaries（禁止事项）
- 禁止自动执行 `git push`、删除文件、修改生产配置；不改动 `go.mod` 的 `replace` 指向（本地 `../raven-onnxruntime` 必须存在）。
- 禁止提交：`data/`（运行时数据）、`models/`（符号链接）、`logs/`、`.env` / 密钥 / 客户数据、生成产物（`*.pb.go`、`dist/`、`web/` 的构建产物）、IDE 文件（`.idea/`、`.vscode/`）、`lib/*.h`。
- 禁止硬编码 switch/case 判断类型、禁止子包反向依赖根包、禁止新增散文件挂根目录、禁止重构时顺手改动 `core` 接口。
- 禁止共享可变字段跨锁读写（数据竞争）；禁止破坏既有锁序（如 c.mu → ce.mu 的反向获取，会形成死锁环）。
- 契约类改动（视频 `data_key`）必须同步 `contracts/video-data-key-contract.json`（本仓库 + raven-console），否则 CI `contract` job 显红。
- 需求不清晰时先提问，不要假设。

## PR & Commit
- 分支命名：`feature/*`、`fix/*`、`refactor/*`、`docs/*`
- Commit 使用 Conventional Commits：`<type>(<scope>): <description>`，type ∈ feat/fix/refactor/docs/test/chore，scope ∈ pipeline/api/store/inference/integration/channel/config
- PR 标题简洁描述变更，描述中说明测试情况（按 Testing 节 Q5-T08 五要素：Strategy / Oracle / Mutation Thinking / Risk Gate / Evidence）；提交前走评审自查清单（依赖方向 / 文件归属 / 注册测试 / 热路径分配 / 迁移 DEFAULT 与 `sql.Null*` / 并发字段单锁归属与锁序（§17））
- 改动前先阅读相关现有代码、测试与对应规范文档（`doc/develop/项目代码编写约束及规范.md`、设计手册）

## Security
- 所有用户输入必须校验（HTTP 参数、JSON body、WebSocket 消息、ROI/规则配置）
- 认证用 JWT + API Key 复合认证，敏感操作需角色 / 权限检查
- 日志用 zap（logger 模块），永不在日志中输出密码、token、密钥或敏感用户数据
- 跨通道 / 事件 / 规则数据传递遵循受控接口（AIDataBus / StageData），不做不受控的全局旁路
