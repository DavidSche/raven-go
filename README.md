# raven-go

> 🆕 **新成员先读**：[doc/开发入门手册.md](doc/开发入门手册.md) —— 项目概览 + Go 速成 + 代码规范；命令与质量门禁速查见下文「开发约定速查」，文档索引见「文档链」。

基于 Go 语言实现的智能视频交互平台，使用 gocv、go-vision 和 gin 框架构建。

## 项目概述

本项目是 基于 Go 语言实现的智能视频交互平台，核心功能包括：

- **实时视频流接入**：支持 RTSP/RTMP/本地文件/USB 摄像头等多种视频源
- **目标检测与实例分割**：基于 YOLOv11/YOLO26 的实时目标检测与分割
- **多目标跟踪**：IoU 跟踪器实现跨帧目标 ID 持久化
- **ROI 规则引擎**：支持闯入检测、停留检测等业务规则
- **低延迟推流**：WebRTC 实时视频流推送
- **元数据同步**：通过 DataChannel 同步检测结果

## 技术栈

| 组件 | 技术选型 |
|------|----------|
| Web 框架 | Gin |
| 视频解码 | gocv (OpenCV Go 绑定) |
| 推理引擎 | go-vision (ONNX Runtime) |
| WebRTC | pion/webrtc |
| 配置管理 | YAML |

## 项目结构

```
raven-go/
├── cmd/
│   └── server/
│       └── main.go              # 应用入口
├── internal/
│   ├── api/                     # HTTP API 层
│   │   ├── handler.go           # 请求处理器
│   │   └── router.go            # 路由配置
│   ├── channel/                 # 通道管理
│   │   ├── channel.go           # 通道实例
│   │   ├── manager.go           # 通道管理器
│   │   └── reader.go            # 视频解码器
│   ├── config/                  # 配置管理
│   │   └── config.go            # 配置结构
│   ├── inference/               # 推理引擎
│   │   ├── detector.go          # 检测器封装
│   │   ├── engine.go            # 推理引擎接口
│   │   └── manager.go           # 推理管理器
│   ├── pipeline/                # 后处理管道
│   │   ├── pipeline.go          # 管道管理
│   │   ├── roi.go               # ROI 规则引擎
│   │   └── tracker.go           # 目标跟踪器
│   └── webrtc/                  # WebRTC
│       ├── endpoint.go          # WebRTC 端点
│       └── track.go             # 视频轨道
├── pkg/
│   ├── types/                   # 类型定义
│   │   ├── classes.go           # 类别定义
│   │   └── types.go             # 核心类型
│   └── utils/                   # 工具函数
│       ├── draw.go              # 绘图工具
│       └── image.go             # 图像处理
├── configs/
│   └── config.yaml              # 配置文件
├── go.mod
└── go.sum
```

## 快速开始

### 环境要求

- Go 1.25+（见 go.mod）
- OpenCV 4.x
- ONNX Runtime

### 安装依赖

```bash
# 安装 OpenCV (Windows)
# 参考: https://opencv.org/releases/

# 安装 ONNX Runtime
# 下载: https://github.com/microsoft/onnxruntime/releases

# 安装 Go 依赖
go mod download
```

### 运行服务

```bash
# 推荐：启动脚本（启动前检测 8080 端口占用，防止二次实例误报"通道不可恢复错误"）
bash scripts/start.sh                 # Linux / macOS / Git Bash
powershell -ExecutionPolicy Bypass -File scripts/start.ps1   # Windows PowerShell

# 直接运行
go run cmd/server/main.go

# 指定配置文件
go run cmd/server/main.go -config ./configs/config.yaml
```

### 构建

```bash
go build -o raven-go ./cmd/server
```

## 开发约定速查

### 质量门禁（提交前必跑）

```bash
./lint.sh            # gofmt → go build → go vet → golangci-lint，任一步失败即中止
./lint.sh --fix      # 自动修复可修复项后全量检查
make lint            # 与 lint.sh 等价（Linux/macOS）
lint.bat             # Windows 版门禁（cmd）
```

安装 pre-commit 钩子（staged .go 文件变更时自动执行门禁）：

```bash
bash scripts/git-hooks/install.sh
```

### 测试与构建

```bash
make test            # 单元测试（自动排除 internal/store/postgres 与 ref/）
go test ./internal/scenario/   # 单包测试
make test-start      # 启动脚本冒烟（start.sh/start.ps1 的 -h / 端口占用拒绝 / stub 启动 HTTP 200）
make build           # 编译全部包（go build ./...）
go vet ./...
```

### 前后端契约同步

- 视频 `data_key` 变更须同步两侧 `contracts/video-data-key-contract.json`（本仓库 + raven-console），否则 CI `contract` job 显红；本地校验：`python scripts/check_video_data_key_contract.py contracts/video-data-key-contract.json ../raven-console/contracts/video-data-key-contract.json`（CI 中为 `python3`）

### 发版构建

```bash
make release VERSION=x.y.z   # 自动构建前端 raven-console → web/ → 后端二进制 + 源码快照 → dist/ + SHA256SUMS
```

> ⚠️ go.mod 通过 `replace` 依赖同级 `../raven-onnxruntime`，本地开发需保证该目录存在（CI 已处理）。

### 启动服务（带端口占用检测）

```bash
bash scripts/start.sh -h                              # 参数说明（Linux / macOS / Git Bash）
powershell -ExecutionPolicy Bypass -File scripts/start.ps1 -h   # Windows PowerShell
bash scripts/start.sh                                 # 直接启动（读取 configs/config.yaml）
```

> 启动前自动检测 8080 端口占用，防止二次实例误报"通道不可恢复错误"；参数详解见入门指南 §3.3 / §8.6。

## API 接口

### 通道管理

| 方法 | 路径 | 描述 |
|------|------|------|
| POST | `/api/v1/channels` | 创建通道 |
| GET | `/api/v1/channels` | 获取通道列表 |
| GET | `/api/v1/channels/:id` | 获取通道详情 |
| PUT | `/api/v1/channels/:id` | 更新通道 |
| DELETE | `/api/v1/channels/:id` | 删除通道 |

### WebRTC

| 方法 | 路径 | 描述 |
|------|------|------|
| POST | `/api/v1/webrtc/offer` | 处理 SDP Offer |
| POST | `/api/v1/webrtc/ice` | 添加 ICE Candidate |
| DELETE | `/api/v1/webrtc/close/:peer_id` | 关闭连接 |

### ROI 管理

| 方法 | 路径 | 描述 |
|------|------|------|
| POST | `/api/v1/roi` | 创建 ROI |
| GET | `/api/v1/roi/:id` | 获取 ROI |
| DELETE | `/api/v1/roi/:id` | 删除 ROI |

### 统计信息

| 方法 | 路径 | 描述 |
|------|------|------|
| GET | `/api/v1/stats` | 获取统计信息 |

## 配置说明

```yaml
server:
  host: "0.0.0.0"
  port: 8080
  mode: "debug"          # debug/release

inference:
  mode: "thread"         # thread/process
  max_batch: 4           # 最大批处理数
  queue_size: 32         # 任务队列大小

model:
  type: "yolov11"        # yolov11/yolov11-seg/yolov11-pose
  model_path: "./models/yolo11m.onnx"
  onnx_lib_path: "./lib/onnxruntime.dll"
  use_cuda: true
  conf_threshold: 0.45
  iou_threshold: 0.5

channel:
  max_channels: 16
  frame_queue_size: 4
  result_queue_size: 4

webrtc:
  ice_servers:
    - urls: ["stun:stun.l.google.com:19302"]
  video_codec: "VP8"
  bitrate: 2000000

tracker:
  type: "iou"
  max_age: 30
  min_hits: 3
  iou_threshold: 0.3
```

## 核心模块

### 通道管理 (Channel)

每个通道代表一路视频源，独立管理解码、推理和后处理流程：

```go
channel := channel.NewChannel(id, source, cfg)
channel.Start()
channel.Stop()
```

### 推理引擎 (Inference)

支持 YOLOv11 系列模型，支持检测、分割、姿态估计：

```go
engine, _ := inference.NewYOLOv11Engine(cfg)
detections, _ := engine.Predict(img)
```

### 后处理管道 (Pipeline)

可插拔的后处理阶段链：

```go
pipeline := pipeline.NewPipeline()
pipeline.AddStage(pipeline.NewTrackerStage(30, 3, 0.3))
pipeline.AddStage(pipeline.NewFilterStage())
results := pipeline.Process(detections)
```

### WebRTC 推流

实时视频流推送和元数据同步：

```go
endpoint, _ := webrtc.NewEndpoint(cfg)
pc, _ := endpoint.CreatePeerConnection(peerID, channelID)
answer, _ := pc.HandleOffer(offer)
```

## 架构图

```
┌─────────────────────────────────────────────────────────────┐
│                      Gin HTTP Server                         │
│  ┌─────────────────────────────────────────────────────────┐│
│  │                    API Handlers                          ││
│  │  /channels  │  /webrtc  │  /roi  │  /stats              ││
│  └─────────────────────────────────────────────────────────┘│
└─────────────────────────────────────────────────────────────┘
                              │
        ┌─────────────────────┼─────────────────────┐
        ▼                     ▼                     ▼
┌───────────────┐    ┌───────────────┐    ┌───────────────┐
│ChannelManager │    │InferenceMgr   │    │WebRTCEndpoint │
│               │    │               │    │               │
│ ┌───────────┐ │    │ ┌───────────┐ │    │ ┌───────────┐ │
│ │ Channel 1 │ │───▶│ │  Worker   │ │───▶│ │  Track    │ │
│ │ Channel 2 │ │    │ │  Engine   │ │    │ │DataChannel│ │
│ │ Channel N │ │    │ └───────────┘ │    │ └───────────┘ │
│ └───────────┘ │    └───────────────┘    └───────────────┘
└───────────────┘
        │
        ▼
┌───────────────┐
│ VideoReader   │
│ (gocv)        │
│ RTSP/RTMP/USB │
└───────────────┘
```

## 文档链

| 文档 | 定位 | 阅读时机 |
|------|------|----------|
| [doc/开发入门手册.md](doc/开发入门手册.md) | 新成员入门（项目概览 + Go 速成 + 代码规范） | 第一天 |
| [doc/智能视频交互平台设计手册-go版本v6.0.0.md](doc/智能视频交互平台设计手册-go版本v6.0.0.md) | 系统设计手册 v6.0.0（含分册：核心模块 / 领域模型 / 二次开发 / 仿真测试 / 性能优化与运维 / API 与前端交互 / Integration 与扩展） | 深入某子系统前 |
| [doc/二次开发手册.md](doc/二次开发手册.md) | 二次开发指引 | 扩展功能时 |
| [doc/部署安装手册.md](doc/部署安装手册.md) | 部署安装步骤 | 部署时 |
| [doc/方案包.md](doc/方案包.md) | 场景包（场景包体系与增量同步）设计 | 涉及场景包开发时 |
| [doc/场景使用手册.md](doc/场景使用手册.md) / [doc/raven用户手册.md](doc/raven用户手册.md) | 用户操作指南 | 使用功能时 |
| [doc/落地实施方案/](doc/落地实施方案/) | 各场景包（AI 商店 / 体育分析 / 安防…）落地实施文档 | 按场景查阅 |
| [doc/专利申请书初稿/](doc/专利申请书初稿/) | 技术发明专利申报材料（交底 / 权利要求书 / 说明书 / 检索报告） | 申报相关 |
| [docs/release.md](docs/release.md) | 发版流程说明 | 发版时 |
| [doc/项目代码编写约束及规范.md](doc/项目代码编写约束及规范.md) | 代码规范与约束 | 提交代码前 |

> 前端配套（raven-console）文档链见 raven-console 仓库 README（入门指南 / 设计手册 / 日志使用说明）。

## 许可证

MIT License
