# ============================================================================
# raven-go / raven-console 发版构建脚本（Windows / PowerShell）
#
# 与 scripts/build.sh 功能一致，产物为 .zip：
#   raven-go-<VERSION>-<os>-<arch>.zip       后端发版包（server + CLI 工具 + configs/web/scene_packages[/lib]）
#   raven-console-<VERSION>.zip              前端发版包（dist 构建产物 + package 清单）
#   raven-go-src-<VERSION>.zip               后端源码快照（排除运行时数据/构建产物）
#   raven-console-src-<VERSION>.zip          前端源码快照
#   SHA256SUMS                               全部产物校验和
#
# 用法：
#   powershell -ExecutionPolicy Bypass -File scripts/build.ps1 [VERSION] [platform...]
#   示例：
#     powershell -File scripts/build.ps1                  # 版本取当前时间，默认平台
#     powershell -File scripts/build.ps1 1.2.3            # 指定版本 v1.2.3
#     powershell -File scripts/build.ps1 1.2.3 windows/amd64   # 只打 Windows
#
# 环境变量：
#   INCLUDE_LIBS=1|0|auto   Windows 包是否携带 lib/（onnxruntime dll + ffmpeg）。
#                           auto：本机为 Windows 时默认包含（默认值）
#
# 前置要求：Go、Node.js/npm、Git、同级目录 raven-console、同级 ../raven-onnxruntime
#           （go.mod replace 依赖）。
# ============================================================================
$ErrorActionPreference = "Stop"

$SCRIPT_DIR = Split-Path -Parent $MyInvocation.MyCommand.Path
$RAVEN_GO = Split-Path -Parent $SCRIPT_DIR                       # ...\raven-go
$WORKSPACE = Split-Path -Parent $RAVEN_GO
$RAVEN_CONSOLE = Join-Path $WORKSPACE "raven-console"
$DIST = Join-Path $WORKSPACE "dist"
$STAGE = Join-Path $DIST "_stage"

# ---------------------------------------------------------------- 版本解析
$VERSION = ""
if ($args.Count -gt 0 -and -not [string]::IsNullOrWhiteSpace($args[0])) {
    $VERSION = $args[0].TrimStart("v")
} else {
    $VERSION = Get-Date -Format "yyyyMMdd-HHmm"
}
$BUILD_TAG = "v$VERSION"
$COMMIT = (git -C $RAVEN_GO rev-parse --short HEAD 2>$null)
if (-not $COMMIT) { $COMMIT = "unknown" }
$BUILD_DATE = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")

$PLATFORMS = @("windows/amd64", "linux/amd64")
if ($args.Count -gt 1) {
    $PLATFORMS = @()
    for ($i = 1; $i -lt $args.Count; $i++) { $PLATFORMS += $args[$i] }
}
$LDFLAGS = "-s -w -X main.version=$BUILD_TAG -X main.commit=$COMMIT -X main.buildDate=$BUILD_DATE"
$INCLUDE_LIBS = if ($env:INCLUDE_LIBS) { $env:INCLUDE_LIBS } else { "auto" }

function Step([string]$msg) { Write-Host ""; Write-Host "====> $msg" }
function ExeName([string]$os) { if ($os -eq "windows") { ".exe" } else { "" } }

Write-Host "============================================================"
Write-Host " raven 发版构建 (PowerShell)"
Write-Host " version   : $BUILD_TAG"
Write-Host " commit    : $COMMIT"
Write-Host " build_date: $BUILD_DATE"
Write-Host " platforms : $($PLATFORMS -join ', ')"
Write-Host " output    : $DIST"
Write-Host "============================================================"

if (-not (Test-Path $RAVEN_CONSOLE)) { throw "未找到 $RAVEN_CONSOLE" }
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw "未找到 go" }
if (-not (Get-Command npm -ErrorAction SilentlyContinue)) { throw "未找到 npm" }

if (Test-Path $DIST) { Remove-Item -Recurse -Force $DIST }
New-Item -ItemType Directory -Path $STAGE -Force | Out-Null

# ---------------------------------------------------------------- 1/5 前端构建
Step "[1/5] 构建前端 raven-console -> web/ 与前端发版包"
Set-Location $RAVEN_CONSOLE
# 已存在 node_modules 时跳过安装（避免全量重装时锁定文件 EPERM；构建产物由 vite 独立生成）
if (-not (Test-Path node_modules)) {
    if (Test-Path package-lock.json) { npm ci } else { npm install }
}
npm run build    # tsc -b && vite build

$webDir = Join-Path $RAVEN_GO "web"
if (Test-Path $webDir) { Remove-Item -Recurse -Force $webDir }
New-Item -ItemType Directory -Path $webDir -Force | Out-Null
Copy-Item -Path (Join-Path $RAVEN_CONSOLE "dist\*") -Destination $webDir -Recurse -Force
$fileCount = (Get-ChildItem -Path $webDir -Recurse -File).Count
Write-Host "web/ 已同步（$fileCount 个文件）"

# ---------------------------------------------------------------- 2/5 交叉编译
Step "[2/5] 交叉编译后端二进制"
$env:CGO_ENABLED = "0"
foreach ($plat in $PLATFORMS) {
    $parts = $plat.Split("/")
    $os = $parts[0]; $arch = $parts[1]
    $ext = ExeName $os
    Write-Host "---- 编译 $plat ----"
    $binDir = Join-Path $STAGE "bin-$os-$arch"
    New-Item -ItemType Directory -Path $binDir -Force | Out-Null
    $env:GOOS = $os; $env:GOARCH = $arch
    $bins = @{ "raven-go" = "./cmd/server"; "check_model_types" = "./cmd/check_model_types"; "validate_manifests" = "./cmd/validate_manifests" }
    foreach ($k in $bins.Keys) {
        Write-Host "  $k$ext"
        Push-Location $RAVEN_GO
        try {
            go build -trimpath -ldflags $LDFLAGS -o (Join-Path $binDir "$k$ext") $bins[$k]
            if ($LASTEXITCODE -ne 0) { throw "go build 失败: $k" }
        } finally {
            Pop-Location
        }
    }
}
Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue

# ---------------------------------------------------------------- 3/5 后端发版包
Step "[3/5] 组装后端发版包"
foreach ($plat in $PLATFORMS) {
    $parts = $plat.Split("/")
    $os = $parts[0]; $arch = $parts[1]
    $ext = ExeName $os
    $name = "raven-go-$VERSION-$os-$arch"
    $dir = Join-Path $STAGE $name
    if (Test-Path $dir) { Remove-Item -Recurse -Force $dir }
    New-Item -ItemType Directory -Path (Join-Path $dir "data") -Force | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $dir "models") -Force | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $dir "logs") -Force | Out-Null

    $binDir = Join-Path $STAGE "bin-$os-$arch"
    Copy-Item (Join-Path $binDir "raven-go$ext"), (Join-Path $binDir "check_model_types$ext"), (Join-Path $binDir "validate_manifests$ext") -Destination $dir
    Copy-Item (Join-Path $RAVEN_GO "configs") -Destination $dir -Recurse
    Copy-Item (Join-Path $RAVEN_GO "web") -Destination $dir -Recurse
    Copy-Item (Join-Path $RAVEN_GO "scene_packages") -Destination $dir -Recurse

    $includeLib = $false
    if ($os -eq "windows") {
        if ($INCLUDE_LIBS -eq "1" -or ($INCLUDE_LIBS -eq "auto" -and $env:OS -eq "Windows_NT")) { $includeLib = $true }
    }
    if ($includeLib) {
        Copy-Item (Join-Path $RAVEN_GO "lib") -Destination $dir -Recurse
        Write-Host "  $name : 已包含 lib/（onnxruntime + ffmpeg）"
    } else {
        New-Item -ItemType Directory -Path (Join-Path $dir "lib") -Force | Out-Null
        Write-Host "  $name : lib/ 留空（请按部署平台提供 onnxruntime / ffmpeg 运行库）"
    }

    if ($os -eq "linux") {
        $svc = Join-Path $RAVEN_GO "scripts/raven-go.service"
        if (Test-Path $svc) { Copy-Item $svc -Destination $dir }
    }

    Set-Content -Path (Join-Path $dir "raven-go.env") -Value @(
        "RAVEN_CONFIG=./configs/config.yaml",
        "LD_LIBRARY_PATH=./lib`$LD_LIBRARY_PATH"
    )
    Set-Content -Path (Join-Path $dir "VERSION") -Value $BUILD_TAG
    Set-Content -Path (Join-Path $dir "BUILD_INFO") -Value @(
        "version   : $BUILD_TAG",
        "commit    : $COMMIT",
        "build_date: $BUILD_DATE",
        "go        : $(go version)",
        "platform  : $os/$arch"
    )

    $zip = Join-Path $DIST "$name.zip"
    Compress-Archive -Path $dir -DestinationPath $zip
    Write-Host "  OK $zip"
}

# ---------------------------------------------------------------- 4/5 前端发版包 + 源码快照
Step "[4/5] 前端发版包 + 源码快照"
$fname = "raven-console-$VERSION"
$fdir = Join-Path $STAGE $fname
if (Test-Path $fdir) { Remove-Item -Recurse -Force $fdir }
New-Item -ItemType Directory -Path $fdir -Force | Out-Null
Copy-Item (Join-Path $RAVEN_CONSOLE "dist") -Destination $fdir -Recurse
Copy-Item (Join-Path $RAVEN_CONSOLE "package.json"), (Join-Path $RAVEN_CONSOLE "package-lock.json") -Destination $fdir -ErrorAction SilentlyContinue
Set-Content -Path (Join-Path $fdir "VERSION") -Value $BUILD_TAG
Set-Content -Path (Join-Path $fdir "README.md") -Value @(
    "# raven-console 发版包",
    "",
    "本包为前端构建产物 dist/ + 构建清单（package.json / package-lock.json）。",
    "",
    "## 部署方式",
    "- 后端同机：将 dist/ 内容复制到 raven-go 部署目录的 web/ 下；",
    "- 独立部署：将 dist/ 交给任意静态服务器（nginx 等）托管，并反向代理 /api 到 raven-go。",
    "",
    "## 从源码重建",
    "    npm ci && npm run build"
)
Compress-Archive -Path $fdir -DestinationPath (Join-Path $DIST "$fname.zip")
Write-Host "  OK $DIST\$fname.zip"

Write-Host "  -- 源码快照 --"
# 注意：robocopy /XD 使用完整路径（裸名称会按任意层级同名匹配，误删 internal/inference/models 等源码包）
function New-RobocopyExcludes([string[]]$paths, [string[]]$files) {
    $a = @("/E")
    foreach ($p in $paths) { $a += @("/XD", $p) }
    $a += @("/XF") + $files
    $a += @("/NFL", "/NDL", "/NJH", "/NJS", "/NP")
    return ,$a
}

$goExclude = @(
    (Join-Path $RAVEN_GO ".git"), (Join-Path $RAVEN_GO "data"), (Join-Path $RAVEN_GO "logs"),
    (Join-Path $RAVEN_GO "models"), (Join-Path $RAVEN_GO "lib"), (Join-Path $RAVEN_GO "web"),
    (Join-Path $RAVEN_GO "dist"), (Join-Path $RAVEN_GO ".idea"), (Join-Path $RAVEN_GO ".trae")
)
$srcGo = Join-Path $STAGE "src-raven-go"
if (Test-Path $srcGo) { Remove-Item -Recurse -Force $srcGo }
$goArgs = New-RobocopyExcludes $goExclude @("*.log")
robocopy $RAVEN_GO $srcGo @goArgs | Out-Null
if ($LASTEXITCODE -ge 8) { throw "robocopy 失败: raven-go 源码快照" }
Compress-Archive -Path $srcGo -DestinationPath (Join-Path $DIST "raven-go-src-$VERSION.zip")
Write-Host "  OK $DIST\raven-go-src-$VERSION.zip"

$consoleExclude = @(
    (Join-Path $RAVEN_CONSOLE ".git"), (Join-Path $RAVEN_CONSOLE "node_modules"),
    (Join-Path $RAVEN_CONSOLE "dist"), (Join-Path $RAVEN_CONSOLE ".vite")
)
$srcConsole = Join-Path $STAGE "src-raven-console"
if (Test-Path $srcConsole) { Remove-Item -Recurse -Force $srcConsole }
$consoleArgs = New-RobocopyExcludes $consoleExclude @("*.tsbuildinfo")
robocopy $RAVEN_CONSOLE $srcConsole @consoleArgs | Out-Null
if ($LASTEXITCODE -ge 8) { throw "robocopy 失败: raven-console 源码快照" }
Compress-Archive -Path $srcConsole -DestinationPath (Join-Path $DIST "raven-console-src-$VERSION.zip")
Write-Host "  OK $DIST\raven-console-src-$VERSION.zip"

# ---------------------------------------------------------------- 5/5 校验和
Step "[5/5] 生成 SHA256 校验和"
$lines = Get-ChildItem $DIST -Filter "*.zip" | Sort-Object Name | ForEach-Object {
    $h = (Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLower()
    "$h  $($_.Name)"
}
$lines | Set-Content (Join-Path $DIST "SHA256SUMS")
Write-Host "  OK $DIST\SHA256SUMS"

Write-Host ""
Write-Host "============================================================"
Write-Host " 发版构建完成：$BUILD_TAG"
Write-Host " 产物：$DIST"
Write-Host " 校验：cd $DIST; Get-FileHash -Algorithm SHA256 * | Format-Table"
Write-Host "============================================================"
