# Contributing to vita2ctf

Thanks for your interest in contributing to **vita2ctf**! Bug reports, icon mapping improvements, documentation fixes, and pull requests are all welcome.

---

## Important Legal Rule

**Never commit proprietary Sony files** (`.rco`, `.prx`, `.ptf` dumps, firmware files) or third-party binaries from `tools/` or `dist/` into the repository.  
Unit tests should only use small synthetic fixtures generated at runtime or minimal XML files.

---

## Development Setup

### Prerequisites

- **Go 1.22+**
- *(Optional, for full `.ctf` end-to-end testing)* Run `./install-tools.sh` (Linux) or `.\install-tools.ps1` (Windows)

### Running Tests

```bash
go vet ./...
go test -v ./...
```

### Building

```bash
# Linux
make build-linux

# Windows (PowerShell)
.\build.ps1

# All release targets (Linux, Windows, macOS)
make release
```

---

## How to Contribute

### Reporting Bugs

When opening an issue, please include:

- Your OS (`Linux` / `Windows` / `macOS`) and Go version (if building from source)
- The exact command you ran (ideally with `-v` verbose logs)
- Output of `vita2ctf check-tools`
- Whether the issue reproduces with `--assets-only`

### Improving Icon Mappings

If a PS Vita icon maps better to a different PSP XMB resource or needs an additional fallback:

1. Edit [`configs/icon_mapping.json`](configs/icon_mapping.json).
2. Run `go test ./internal/mapper/...` to validate the JSON schema and fallback rules.
3. Open a pull request explaining the target PSP firmware (6.60 / 6.61) and RCO resource name.

### Submitting Pull Requests

1. Fork the repository and create a feature branch (`git checkout -b feat/my-change`).
2. Keep changes focused and well-tested.
3. Format code with `gofmt -s -w .` and verify `go vet ./...` and `go test ./...` pass.
4. Open a pull request with a clear description of what changed and why.

---

## License

By contributing, you agree that your contributions will be licensed under the [MIT License](LICENSE).
