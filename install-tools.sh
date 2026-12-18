#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TOOLS_DIR="${1:-${SCRIPT_DIR}/tools}"
RCOMAGE_DIR="${TOOLS_DIR}/Rcomage"
TMP_DIR="$(mktemp -d -t vita2ctf-tools-XXXXXX)"

cleanup() {
    rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

need_cmd() {
    if ! command -v "$1" >/dev/null 2>&1; then
        echo "Error: '$1' is required but not installed." >&2
        return 1
    fi
}

echo "Installing Linux CLI tools into ${TOOLS_DIR} ..."
mkdir -p "${RCOMAGE_DIR}"

# ------------------------------------------------------------------
# 1. Build RCOMage natively from source (kakaroto/RCOMage)
#    Provides both `rcomage` (.rco dump/compile) and `rcomage vagenc` (.wav -> .vag)
# ------------------------------------------------------------------
echo "[1/2] Building RCOMage natively for Linux..."
for dep in git gcc make autoconf automake pkg-config; do
    if ! need_cmd "${dep}"; then
        echo "Install build prerequisites first:" >&2
        echo "  Debian/Ubuntu: sudo apt install -y git build-essential autoconf automake libtool pkg-config libxml2-dev zlib1g-dev curl unzip" >&2
        echo "  Fedora:        sudo dnf install -y git gcc make autoconf automake libtool pkgconf-pkg-config libxml2-devel zlib-devel curl unzip" >&2
        echo "  Arch Linux:    sudo pacman -S --needed git base-devel libxml2 zlib curl unzip" >&2
        exit 1
    fi
done

git clone --depth 1 https://github.com/kakaroto/RCOMage.git "${TMP_DIR}/RCOMage"
pushd "${TMP_DIR}/RCOMage" >/dev/null

if [[ -x "./autogen.sh" ]]; then
    ./autogen.sh
elif [[ ! -f "./configure" ]]; then
    autoreconf -fi
fi

if [[ -f "./configure" ]]; then
    ./configure
fi
make -j"$(nproc 2>/dev/null || echo 2)"

RCO_BIN="$(find . -maxdepth 3 -type f -name 'rcomage' -perm -111 | head -n 1 || true)"
if [[ -z "${RCO_BIN}" ]]; then
    echo "Error: compiled rcomage binary not found after make." >&2
    exit 1
fi

install -m 755 "${RCO_BIN}" "${RCOMAGE_DIR}/rcomage"
find . -maxdepth 3 -type f -name '*.ini' -exec cp -f {} "${RCOMAGE_DIR}/" \;
popd >/dev/null
echo "      RCOMage installed at ${RCOMAGE_DIR}/rcomage"

# ------------------------------------------------------------------
# 2. Download vgmstream-cli (official latest Linux release)
# ------------------------------------------------------------------
echo "[2/2] Downloading vgmstream-cli (latest Linux release)..."
need_cmd curl
need_cmd unzip

VGM_ZIP="${TMP_DIR}/vgmstream-linux.zip"
VGM_EXTRACT="${TMP_DIR}/vgmstream"
curl -fL "https://github.com/vgmstream/vgmstream/releases/latest/download/vgmstream-linux.zip" -o "${VGM_ZIP}"
mkdir -p "${VGM_EXTRACT}"
unzip -qo "${VGM_ZIP}" -d "${VGM_EXTRACT}"

cp -rf "${VGM_EXTRACT}/"* "${TOOLS_DIR}/"
if [[ -f "${TOOLS_DIR}/vgmstream-cli" ]]; then
    chmod +x "${TOOLS_DIR}/vgmstream-cli"
fi
echo "      vgmstream-cli installed in ${TOOLS_DIR}"

echo ""
echo "Done! Installed tools in ${TOOLS_DIR}:"
ls -la "${TOOLS_DIR}" "${RCOMAGE_DIR}"
echo ""
echo "Note: PSP .gim texture encoding and CXMB 6.60/6.61 .ctf packing are built natively into vita2ctf (no Wine needed)."
echo "Verify with: ./dist/vita2ctf-linux-amd64 check-tools"
