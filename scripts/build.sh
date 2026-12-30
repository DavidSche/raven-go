#!/usr/bin/env bash
# ============================================================================
# raven-go / raven-console 发版构建脚本（canonical / bash）
#
# 产出目录：workspace 根目录 dist/
#   raven-go-<VERSION>-<os>-<arch>.tar.gz       后端发版包（server + CLI 工具 + configs/web/scene_packages[/lib]）
#   raven-console-<VERSION>.tar.gz              前端发版包（dist 构建产物 + package 清单）
#   raven-go-src-<VERSION>.tar.gz               后端源码快照（排除运行时数据/构建产物）
#   raven-console-src-<VERSION>.tar.gz          前端源码快照
#   SHA256SUMS                                  全部产物校验和
#
# 用法：
#   bash scripts/build.sh [VERSION] [platform...]
#   示例：
#     bash scripts/build.sh                 # 版本取当前时间 v20260803-1600，默认平台
#     bash scripts/build.sh 1.2.3           # 指定版本 v1.2.3
#     bash scripts/build.sh 1.2.3 "windows/amd64"   # 只打 Windows
#
# 环境变量：
#   INCLUDE_LIBS=1|0|auto   Windows 包是否携带 lib/（onnxruntime dll + ffmpeg）。
#                           auto：本机为 Windows 时默认包含（默认值）
#
# 前置要求：Go、Node.js/npm、Git Bash、同级目录 raven-console、同级 ../raven-onnxruntime
#           （go.mod replace 依赖）。
# ============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RAVEN_GO="$(dirname "$SCRIPT_DIR")"                       # .../raven-go
WORKSPACE="$(dirname "$RAVEN_GO")"                        # 两个仓库的上级目录
RAVEN_CONSOLE="$WORKSPACE/raven-console"
DIST="$WORKSPACE/dist"
STAGE="$DIST/_stage"

# ---------------------------------------------------------------- 版本解析
RAW_VERSION="${1:-}"
VERSION="${RAW_VERSION#v}"                                # 去掉可选 v 前缀
if [ -z "$VERSION" ]; then
  VERSION="$(date +%Y%m%d-%H%M)"
fi
BUILD_TAG="v${VERSION}"
COMMIT="$(git -C "$RAVEN_GO" rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

shift 2>/dev/null || true
if [ "$#" -gt 0 ]; then
  PLATFORMS="$*"
else
  PLATFORMS="windows/amd64 linux/amd64"
fi

LDFLAGS="-s -w -X main.version=${BUILD_TAG} -X main.commit=${COMMIT} -X main.buildDate=${BUILD_DATE}"
INCLUDE_LIBS="${INCLUDE_LIBS:-auto}"

if command -v sha256sum >/dev/null 2>&1; then
  SHA_CMD="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
  SHA_CMD="shasum -a 256"
else
  SHA_CMD=""
fi

step() { echo; echo "====> $*"; }

echo "============================================================"
echo " raven 发版构建"
echo " version   : $BUILD_TAG"
echo " commit    : $COMMIT"
echo " build_date: $BUILD_DATE"
echo " platforms : $PLATFORMS"
echo " output    : $DIST"
echo "============================================================"

[ -d "$RAVEN_CONSOLE" ] || { echo "ERROR: 未找到 $RAVEN_CONSOLE"; exit 1; }
command -v go >/dev/null || { echo "ERROR: 未找到 go"; exit 1; }
command -v npm >/dev/null || { echo "ERROR: 未找到 npm"; exit 1; }

rm -rf "$DIST"
mkdir -p "$STAGE"

# ---------------------------------------------------------------- 1/5 前端构建
step "[1/5] 构建前端 raven-console → web/ 与前端发版包"
cd "$RAVEN_CONSOLE"
# 已存在 node_modules 时跳过安装（避免全量重装时锁定文件 EPERM；构建产物由 vite 独立生成）
if [ ! -d node_modules ]; then
  if [ -f package-lock.json ]; then
    npm ci
  else
    npm install
  fi
fi
npm run build    # tsc -b && vite build

# 同步构建产物到 raven-go/web/（后端运行时静态资源）
rm -rf "$RAVEN_GO/web"
mkdir -p "$RAVEN_GO/web"
cp -r "$RAVEN_CONSOLE/dist/"* "$RAVEN_GO/web/"
echo "web/ 已同步（$(find "$RAVEN_GO/web" -type f | wc -l | tr -d ' ') 个文件）"

# ---------------------------------------------------------------- 2/5 交叉编译
step "[2/5] 交叉编译后端二进制（$PLATFORMS）"
for plat in $PLATFORMS; do
  os="${plat%/*}"
  arch="${plat#*/}"
  ext=""
  [ "$os" = "windows" ] && ext=".exe"

  echo "---- 编译 $plat ----"
  mkdir -p "$STAGE/bin-$os-$arch"
  for spec in "raven-go:./cmd/server" "check_model_types:./cmd/check_model_types" "validate_manifests:./cmd/validate_manifests"; do
    name="${spec%%:*}"
    main="${spec#*:}"
    echo "  $name$ext"
    (cd "$RAVEN_GO" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
      go build -trimpath -ldflags "$LDFLAGS" -o "$STAGE/bin-$os-$arch/$name$ext" "$main")
  done
done

# ---------------------------------------------------------------- 3/5 后端发版包
step "[3/5] 组装后端发版包"
for plat in $PLATFORMS; do
  os="${plat%/*}"
  arch="${plat#*/}"
  ext=""
  [ "$os" = "windows" ] && ext=".exe"

  name="raven-go-$VERSION-$os-$arch"
  dir="$STAGE/$name"
  rm -rf "$dir"
  mkdir -p "$dir/data" "$dir/models" "$dir/logs"

  cp "$STAGE/bin-$os-$arch/raven-go$ext" "$STAGE/bin-$os-$arch/check_model_types$ext" \
     "$STAGE/bin-$os-$arch/validate_manifests$ext" "$dir/"
  cp -r "$RAVEN_GO/configs" "$dir/"
  cp -r "$RAVEN_GO/web" "$dir/"
  cp -r "$RAVEN_GO/scene_packages" "$dir/"

  include_lib=0
  if [ "$os" = "windows" ]; then
    if [ "$INCLUDE_LIBS" = "1" ] || { [ "$INCLUDE_LIBS" = "auto" ] && { [ "${OSTYPE:-}" = "msys" ] || [ "${OSTYPE:-}" = "cygwin" ]; }; }; then
      include_lib=1
    fi
  fi
  if [ "$include_lib" = "1" ]; then
    cp -r "$RAVEN_GO/lib" "$dir/"
    echo "  $name: 已包含 lib/（onnxruntime + ffmpeg）"
  else
    mkdir -p "$dir/lib"
    echo "  $name: lib/ 留空（请按部署平台提供 onnxruntime / ffmpeg 运行库）"
  fi

  if [ "$os" = "linux" ]; then
    cp "$RAVEN_GO/scripts/raven-go.service" "$dir/" 2>/dev/null || true
  fi

  cat > "$dir/raven-go.env" <<EOF
RAVEN_CONFIG=./configs/config.yaml
LD_LIBRARY_PATH=./lib:\$LD_LIBRARY_PATH
EOF

  printf '%s\n' "$BUILD_TAG" > "$dir/VERSION"
  cat > "$dir/BUILD_INFO" <<EOF
version   : $BUILD_TAG
commit    : $COMMIT
build_date: $BUILD_DATE
go        : $(go version)
platform  : $os/$arch
EOF

  (cd "$STAGE" && tar czf "$DIST/raven-go-$VERSION-$os-$arch.tar.gz" "$name")
  echo "  ✔ $DIST/raven-go-$VERSION-$os-$arch.tar.gz"
done

# ---------------------------------------------------------------- 4/5 前端发版包 + 源码快照
step "[4/5] 组装前端发版包"
fname="raven-console-$VERSION"
fdir="$STAGE/$fname"
rm -rf "$fdir"
mkdir -p "$fdir"
cp -r "$RAVEN_CONSOLE/dist" "$fdir/"
cp "$RAVEN_CONSOLE/package.json" "$RAVEN_CONSOLE/package-lock.json" "$fdir/" 2>/dev/null || true
printf '%s\n' "$BUILD_TAG" > "$fdir/VERSION"
cat > "$fdir/README.md" <<'EOF'
# raven-console 发版包

本包为前端构建产物（dist/）+ 构建清单（package.json / package-lock.json）。

## 部署方式
- 后端同机：将 dist/ 内容复制到 raven-go 部署目录的 web/ 下；
- 独立部署：将 dist/ 交给任意静态服务器（nginx 等）托管，并反向代理 /api 到 raven-go。

## 从源码重建
    npm ci && npm run build
EOF
(cd "$STAGE" && tar czf "$DIST/$fname.tar.gz" "$fname")
echo "  ✔ $DIST/$fname.tar.gz"

echo "  -- 源码快照 --"
(cd "$WORKSPACE" && tar czf "$DIST/raven-go-src-$VERSION.tar.gz" \
  --exclude='raven-go/.git' \
  --exclude='raven-go/data' \
  --exclude='raven-go/logs' \
  --exclude='raven-go/models' \
  --exclude='raven-go/lib' \
  --exclude='raven-go/web' \
  --exclude='raven-go/dist' \
  --exclude='raven-go/.idea' \
  --exclude='raven-go/.trae' \
  raven-go)
echo "  ✔ $DIST/raven-go-src-$VERSION.tar.gz"

(cd "$WORKSPACE" && tar czf "$DIST/raven-console-src-$VERSION.tar.gz" \
  --exclude='raven-console/.git' \
  --exclude='raven-console/node_modules' \
  --exclude='raven-console/dist' \
  --exclude='raven-console/.vite' \
  --exclude='raven-console/*.tsbuildinfo' \
  raven-console)
echo "  ✔ $DIST/raven-console-src-$VERSION.tar.gz"

# ---------------------------------------------------------------- 5/5 校验和
step "[5/5] 生成 SHA256 校验和"
if [ -n "$SHA_CMD" ]; then
  (cd "$DIST" && $SHA_CMD raven-go-*.tar.gz raven-console-*.tar.gz > SHA256SUMS)
  echo "  ✔ $DIST/SHA256SUMS"
else
  echo "  ⚠ 未找到 sha256sum/shasum，跳过校验和生成"
fi

echo
echo "============================================================"
echo " 发版构建完成：$BUILD_TAG"
echo " 产物：$DIST"
echo " 校验：cd $DIST && sha256sum -c SHA256SUMS"
echo "============================================================"
