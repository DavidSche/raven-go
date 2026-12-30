# ============================================================================
# raven-go 启动脚本（Windows / PowerShell，带端口占用检测）
#
# 与 scripts/start.sh 功能一致：使用 Get-NetTCPConnection（netstat 兜底）检测端口。
#
# 为什么需要端口检测：
#   2026-08-10 生产事故复盘——端口 8080 被已运行实例占用时二次启动，新实例
#   HTTP server bind 失败触发 graceful shutdown，停止期间通道 context 被取消，
#   reader 报 "[degraded:video_reader] context canceled" 被误判为"不可恢复错误"
#   （前端弹 1501/152 通道永久错误）。本脚本在启动前检测端口，从源头避免。
#
# 用法：
#   powershell -ExecutionPolicy Bypass -File scripts/start.ps1
#   powershell -File scripts/start.ps1 -config .\configs\config.yaml   # 透传参数
#   powershell -File scripts/start.ps1 -h                               # 查看帮助（同 --help）
#   $env:PORT = 9090; powershell -File scripts/start.ps1               # 自定义端口
#   $env:RAVEN_BIN = "D:\raven-go.exe"; powershell -File scripts/start.ps1
#
# 环境变量：
#   PORT            HTTP 监听端口（默认从 configs/config.yaml 读取 server.port，
#                   读不到则 8080；显式设置时优先）
#   RAVEN_BIN       二进制路径（默认：仓库根 raven-go.exe；不存在则 go build）
#   RAVEN_CONFIG    配置文件路径（默认 configs/config.yaml）
# ============================================================================
$ErrorActionPreference = "Stop"

$SCRIPT_DIR = Split-Path -Parent $MyInvocation.MyCommand.Path
$RAVEN_GO = Split-Path -Parent $SCRIPT_DIR
Set-Location $RAVEN_GO

# ---------------------------------------------------------------- 帮助
if ($args -contains '-h' -or $args -contains '--help') {
    Write-Host @'
Usage:
  powershell -ExecutionPolicy Bypass -File scripts/start.ps1 [server-args...]

Start the raven-go server with HTTP-port occupancy detection. If the port is
already in use, the script refuses to start and prints a hint, preventing a
second instance from triggering false "channel unrecoverable error" alerts.

Options:
  -h, --help          show this help and exit
  [server-args...]    passed through to the raven-go binary, e.g.:
                        -config .\configs\config.yaml

Environment variables:
  PORT                HTTP listen port (default: read server.port from
                      configs\config.yaml, fallback 8080)
  RAVEN_BIN           prebuilt binary path (default: repo-root raven-go.exe;
                      built automatically if missing)
  RAVEN_CONFIG        config file path (default: configs\config.yaml)

Examples:
  powershell -ExecutionPolicy Bypass -File scripts/start.ps1
  powershell -ExecutionPolicy Bypass -File scripts/start.ps1 -config .\configs\config.yaml
  $env:PORT = 9090; powershell -File scripts/start.ps1
  $env:RAVEN_BIN = "D:\raven-go.exe"; powershell -File scripts/start.ps1
'@
    exit 0
}

$RAVEN_CONFIG = if ($env:RAVEN_CONFIG) { $env:RAVEN_CONFIG } else { Join-Path $RAVEN_GO "configs\config.yaml" }

# ---------------------------------------------------------------- 端口解析
# 优先级：环境变量 PORT > 配置文件 server 节内 port > 默认 8080
$SERVER_PORT = ""
if ($env:PORT) {
    if ($env:PORT -match '^\d+$') {
        $SERVER_PORT = $env:PORT
    } else {
        Write-Host "WARN: invalid PORT '$($env:PORT)', ignoring" -ForegroundColor Yellow
    }
}
if (-not $SERVER_PORT -and (Test-Path $RAVEN_CONFIG)) {
    # 取 server: 节（server: 至下一个顶层键）内的 port 行，避免误读其它配置节的 port
    $inServer = $false
    foreach ($line in (Get-Content $RAVEN_CONFIG)) {
        if ($line -match '^server:') { $inServer = $true; continue }
        if ($inServer -and $line -match '^[A-Za-z0-9_]+:') { break }
        if ($inServer -and $line -match '^\s*port:\s*(\d+)') {
            $SERVER_PORT = $Matches[1]
            break
        }
    }
}
if (-not $SERVER_PORT) { $SERVER_PORT = "8080" }

# ---------------------------------------------------------------- 端口占用检测
# Get-NetTCPConnection 优先（Win8+/Server 2012+），netstat -ano 兜底；仅匹配 Listen 状态。
# 注意：若两者均不可用（精简系统），检测静默通过（退化为无守卫）。
function Test-PortInUse([int]$port) {
    if (Get-Command Get-NetTCPConnection -ErrorAction SilentlyContinue) {
        $conns = Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue
        if ($conns) { return $true }
    }
    $out = netstat -ano 2>$null | Select-String "LISTENING" | Select-String ":$port\s"
    return [bool]$out
}

if (-not ($SERVER_PORT -match '^\d+$')) { $SERVER_PORT = "8080" }   # 防御：保证后续 [int] 强转安全
if (Test-PortInUse ([int]$SERVER_PORT)) {
    Write-Host "ERROR: port $SERVER_PORT is already in use." -ForegroundColor Red
    Write-Host "  A raven-go instance may already be running."
    Write-Host "  Check the listener:"
    Write-Host "    Get-NetTCPConnection -State Listen -LocalPort $SERVER_PORT"
    Write-Host "    netstat -ano | findstr :$SERVER_PORT"
    Write-Host "  Stop the existing instance first, or set PORT to a different port matching your config."
    exit 1
}

# ---------------------------------------------------------------- 二进制解析
if ($env:RAVEN_BIN) {
    $BIN = $env:RAVEN_BIN
} else {
    $BIN = Join-Path $RAVEN_GO "raven-go.exe"
    if (-not (Test-Path $BIN)) {
        Write-Host "Binary not found, building ./cmd/server ..."
        go build -o $BIN ./cmd/server
    }
}

# ---------------------------------------------------------------- 启动
Write-Host "Starting raven-go (port $SERVER_PORT) ..."
if ((Test-Path $RAVEN_CONFIG) -and -not ($args -match '-config')) {
    & $BIN -config $RAVEN_CONFIG @args
} else {
    & $BIN @args
}
