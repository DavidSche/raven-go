#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="${1:-/opt/raven}"
SERVICE_USER="${2:-raven}"

echo "=========================================="
echo " raven-go deployment script"
echo " install dir: $INSTALL_DIR"
echo " service user: $SERVICE_USER"
echo "=========================================="

if [ "$(id -u)" -ne 0 ]; then
    echo "ERROR: This script must be run as root (or with sudo)."
    exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BUNDLE_DIR="$SCRIPT_DIR"

if [ ! -f "$BUNDLE_DIR/raven-go" ]; then
    echo "ERROR: raven-go binary not found in $BUNDLE_DIR"
    echo "  Run build.sh first, then copy the bundle to this directory."
    exit 1
fi

echo ""
echo "[1/6] Creating service user..."
if id "$SERVICE_USER" &>/dev/null; then
    echo "  User '$SERVICE_USER' already exists, skipping."
else
    useradd -r -s /sbin/nologin "$SERVICE_USER"
    echo "  Created system user '$SERVICE_USER'."
fi

echo ""
echo "[2/6] Installing files to $INSTALL_DIR..."
mkdir -p "$INSTALL_DIR"
cp "$BUNDLE_DIR/raven-go" "$INSTALL_DIR/"
cp -r "$BUNDLE_DIR/configs" "$INSTALL_DIR/"
cp -r "$BUNDLE_DIR/web" "$INSTALL_DIR/"
mkdir -p "$INSTALL_DIR/lib"
mkdir -p "$INSTALL_DIR/models"
mkdir -p "$INSTALL_DIR/data"
mkdir -p "$INSTALL_DIR/logs"

echo ""
echo "[3/6] Installing ONNX Runtime..."
ONNX_RT_VERSION="1.22.0"
ONNX_RT_PKG="onnxruntime-linux-x64-${ONNX_RT_VERSION}"
ONNX_RT_URL="https://github.com/microsoft/onnxruntime/releases/download/v${ONNX_RT_VERSION}/${ONNX_RT_PKG}.tgz"

if [ -f "$INSTALL_DIR/lib/libonnxruntime.so.${ONNX_RT_VERSION}" ]; then
    echo "  ONNX Runtime ${ONNX_RT_VERSION} already installed, skipping."
else
    echo "  Downloading ONNX Runtime ${ONNX_RT_VERSION}..."
    TMPDIR=$(mktemp -d)
    curl -sL "$ONNX_RT_URL" -o "$TMPDIR/onnxruntime.tgz"
    tar xzf "$TMPDIR/onnxruntime.tgz" -C "$TMPDIR"
    cp "$TMPDIR/$ONNX_RT_PKG/lib/libonnxruntime.so.${ONNX_RT_VERSION}" "$INSTALL_DIR/lib/"
    cp "$TMPDIR/$ONNX_RT_PKG/lib/libonnxruntime.so.1" "$INSTALL_DIR/lib/"
    ln -sf "libonnxruntime.so.${ONNX_RT_VERSION}" "$INSTALL_DIR/lib/onnxruntime.so"
    rm -rf "$TMPDIR"
    echo "  ONNX Runtime ${ONNX_RT_VERSION} installed."
fi

echo ""
echo "[4/6] Setting permissions..."
chown -R "$SERVICE_USER:$SERVICE_USER" "$INSTALL_DIR"
chmod +x "$INSTALL_DIR/raven-go"
chmod 755 "$INSTALL_DIR/lib/"*.so*

echo ""
echo "[4.5/6] Checking port 8080 occupancy..."
# 仅警告不阻断：升级部署时旧服务仍在运行属正常；但可提示排查异常二次实例。
if ss -ltn 2>/dev/null | grep -E "[:.]8080[[:space:]]" >/dev/null \
   || netstat -an 2>/dev/null | grep -i listen | grep -E "[:.]8080[[:space:]]" >/dev/null; then
    echo "  WARN: port 8080 is currently in use."
    echo "    - 若为正在运行的 raven-go 服务（升级部署）：正常，安装后 restart 即可。"
    echo "    - 若为未知进程：存在二次实例风险，请先排查："
    echo "        ss -ltn | grep :8080"
fi

echo ""
echo "[5/6] Installing systemd service..."
cat > /etc/systemd/system/raven-go.service <<EOF
[Unit]
Description=raven-go Intelligent Video Analytics Platform
After=network.target

[Service]
Type=simple
User=$SERVICE_USER
Group=$SERVICE_USER
WorkingDirectory=$INSTALL_DIR
Environment=LD_LIBRARY_PATH=$INSTALL_DIR/lib
Environment=RAVEN_CONFIG=$INSTALL_DIR/configs/config.yaml
# 端口占用守卫：8080 已被监听时拒绝启动，防止二次实例（bind 冲突 → shutdown →
# "通道不可恢复错误"误报）。若配置修改了 server.port，需同步修改此处端口号。
ExecStartPre=/bin/sh -c 'ss -ltn 2>/dev/null | grep -E "[:.]8080[[:space:]]" && { echo "raven-go: port 8080 already in use (another instance running?)" >&2; exit 1; }; netstat -an 2>/dev/null | grep -i listen | grep -E "[:.]8080[[:space:]]" && { echo "raven-go: port 8080 already in use (another instance running?)" >&2; exit 1; }; exit 0'
ExecStart=$INSTALL_DIR/raven-go
Restart=on-failure
RestartSec=5
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable raven-go

echo ""
echo "[6/6] Verifying installation..."
echo ""
echo "  Binary:    $INSTALL_DIR/raven-go"
echo "  Config:    $INSTALL_DIR/configs/config.yaml"
echo "  Web UI:    $INSTALL_DIR/web/"
echo "  Models:    $INSTALL_DIR/models/"
echo "  Data:      $INSTALL_DIR/data/"
echo "  Logs:      $INSTALL_DIR/logs/"
echo "  ONNX RT:   $INSTALL_DIR/lib/"
echo ""
echo "  Next steps:"
echo "    1. Copy ONNX models to $INSTALL_DIR/models/"
echo "    2. Edit $INSTALL_DIR/configs/config.yaml"
echo "    3. Update onnx_lib_path in database if needed:"
echo "       curl -s -X PUT http://localhost:8080/api/v1/configs/ai \\"
echo "         -H 'Content-Type: application/json' \\"
echo "         -d '{\"onnx_lib_path\": \"$INSTALL_DIR/lib/onnxruntime.so\"}'"
echo "    4. Start the service:"
echo "       systemctl start raven-go"
echo "       # 服务自带 ExecStartPre 端口守卫：若启动失败并提示"
echo "       # 'port 8080 already in use (another instance running?)'，"
echo "       # 说明已有实例在运行，先 systemctl stop raven-go 再启动"
echo "       # （防止二次实例误报'通道不可恢复错误'）"
echo "    5. Check status:"
echo "       systemctl status raven-go"
echo "       journalctl -u raven-go -f"
echo "    6. 参数参考（开发机）：bash scripts/start.sh -h 查看 PORT/RAVEN_BIN/RAVEN_CONFIG"
echo "       与启动示例（仓库内脚本，部署机不包含；部署机请用 systemd 管理）"
echo ""
echo "  Access: http://<server-ip>:8080"
echo "=========================================="
