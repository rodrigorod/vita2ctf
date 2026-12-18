<p align="center">
  <img src="assets/logo.svg" alt="vita2ctf" width="512">
</p>

<p align="center">
  <strong>Convert PS Vita LiveArea themes to PSP CXMB 6.60 / 6.61 <code>.ctf</code> themes.</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.22+">
  <img src="https://img.shields.io/badge/Platform-Linux%20%7C%20Windows-222?style=flat-square" alt="Linux and Windows">
  <img src="https://img.shields.io/badge/PSP-CXMB%206.60%20%2F%206.61-E60012?style=flat-square" alt="PSP CXMB 6.60/6.61">
  <img src="https://img.shields.io/badge/License-MIT-green?style=flat-square" alt="MIT License">
</p>

---

## Setup

**1. Build** *(requires Go 1.22+)*

```bash
# Linux
make build-linux

# Windows (PowerShell)
.\build.ps1
```

**2. Install external tools** *(RCOMage + vgmstream-cli; GIM encoding and CTF packing are built-in)*

```bash
# Linux (no Wine required)
chmod +x install-tools.sh && ./install-tools.sh
```

```powershell
# Windows
.\install-tools.ps1
```

---

## Usage

**Convert a Vita theme to `.ctf`:**

```bash
vita2ctf convert -i ./my_vita_theme -b ./psp_fw_661 -o ./my_theme.ctf --fw-version 661
```

**Convert images/mapping only (no PSP firmware or external tools needed):**

```bash
vita2ctf convert -i ./my_vita_theme -o ./out_assets --assets-only
```

**Check detected tools:**

```bash
vita2ctf check-tools
```

---

## Base Firmware (`--base-fw`)

`vita2ctf` does not include proprietary Sony files. Dump your own decrypted PSP **6.60** or **6.61** firmware (e.g. via *PSAR Dumper*) and pass the folder containing `vsh/resource/*.rco` (or flat `.rco` files):

```text
psp_fw_661/vsh/resource/
├── topmenu_icon.rco
├── topmenu_plugin.rco
├── system_plugin.rco
└── opening_plugin.rco
```

---

## Flags

| Flag | Description | Default |
| :--- | :--- | :--- |
| `-i, --input` | Vita theme folder, `.zip` archive, or folder of themes for batch mode **(required)** | — |
| `-b, --base-fw` | Decrypted PSP 6.60 / 6.61 firmware folder | — |
| `-o, --output` | Output `.ctf` file (or folder with `--assets-only`) | Auto |
| `--assets-only` | Convert media and mapping only | `false` |
| `--mapping` | Custom icon mapping JSON (overrides [`configs/icon_mapping.json`](configs/icon_mapping.json)) | Embedded |
| `--fw-version` | Target CXMB firmware (`660` or `661`) | `660` |
| `--monthly-bmp` | Generate `01-12.bmp` from Vita wallpapers | `true` |
| `--bgm-to-boot` | Trim Vita BGM into coldboot `snd_boot.vag` | `false` |
| `--boot-duration` | Coldboot clip duration | `4s` |
| `--tools-dir` | Extra folder to search for external tools | — |
| `--keep-temp` | Keep temporary build folder | `false` |
| `-v, --verbose` | Verbose logs | `false` |

---

## Contributing & License

See [CONTRIBUTING.md](CONTRIBUTING.md). Released under the [MIT License](LICENSE).
