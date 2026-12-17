<p align="center">
  <a href="https://decodesrc.com">
    <img src="assets/banner.svg" alt="DecodeSRC CLI — Official Go Client" width="100%">
  </a>
</p>

<p align="center">
  <a href="https://decodesrc.com"><img src="https://img.shields.io/badge/Platform-DecodeSRC.com-10b981?style=flat-square" alt="DecodeSRC"></a>
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.23%2B-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.23+"></a>
  <img src="https://img.shields.io/badge/Dependencies-Zero%20(stdlib)-38bdf8?style=flat-square" alt="Zero Dependencies">
  <a href="https://decodesrc.com/openapi.json"><img src="https://img.shields.io/badge/API-OpenAPI%203.1-6366f1?style=flat-square" alt="OpenAPI 3.1"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-slate?style=flat-square" alt="MIT License"></a>
</p>

**`decodesrc-cli`** is the official, zero-dependency Go command-line client for **[DecodeSRC.com](https://decodesrc.com)** — built for engineering teams, web agencies, and security auditors who need repeatable legacy PHP source recovery, encoder detection, and PHP 8.3–8.5 migration inside local workflows and CI/CD pipelines.

---

## Key Capabilities

- **Zero External Dependencies:** Pure Go standard library — compiles to a single static binary for Linux, macOS, and Windows (`amd64` / `arm64`).
- **Free Pre-Scan (`detect`):** Recursively identifies ionCube, SourceGuardian, Zend Guard, Swoole Compiler, Nu-Coder, phpBolt, and obfuscated files without spending credits.
- **Concurrent Project Recovery (`decode`):** Worker-pool batch processing (`-j N`) that preserves your directory tree and skips unencoded files automatically.
- **PHP 8.3–8.5 Migration (`--php8`):** Optional automated compatibility pre-check and Rector-backed upgrade directly in the same pipeline.
- **Production-Safe API Handling:** Automatic `Idempotency-Key` headers on decode mutations and automatic retry with `Retry-After` backoff on HTTP `429` / `5xx`.

---

## Installation

### Using `go install`
```bash
go install github.com/decodesrc/decodesrc-cli/cmd/decodesrc@latest
```

### Prebuilt Binaries
Download the static binary for your OS/architecture from **[GitHub Releases](https://github.com/decodesrc/decodesrc-cli/releases)** and verify checksums against `SHA256SUMS`.

### Build From Source
```bash
git clone https://github.com/decodesrc/decodesrc-cli.git
cd decodesrc-cli
make build
./bin/decodesrc version
```

---

## Quick Start

### 1. Authenticate
Generate an API key (`src_...`) in your [DecodeSRC account](https://decodesrc.com/me):

```bash
decodesrc auth src_your_api_key_here
```

Or pass it via environment variable (ideal for CI/CD):

```bash
export DECODESRC_API_KEY="src_your_api_key_here"
```

### 2. Check Credit & Pass Balance
```bash
decodesrc credits
```

### 3. Scan a Project for Encoded Files (Free)
```bash
decodesrc detect ./legacy-project
# Machine-readable JSON for scripts / CI:
decodesrc detect --json ./legacy-project
```

### 4. Estimate Credits Before Spending (`--dry-run`)
```bash
decodesrc decode --dry-run ./legacy-project
```

### 5. Decode a Project & Migrate to PHP 8.4
```bash
decodesrc decode ./legacy-project -o ./recovered-project -j 4 --php8 8.4
```

---

## Command Reference

| Command | Description |
|---|---|
| `decodesrc auth <src_key>` | Saves API key to `~/.config/decodesrc/config.json` (`0600`) and verifies credentials |
| `decodesrc credits [--json]` | Displays credit balance and remaining active pass quota |
| `decodesrc detect <path> [-j 4] [--json]` | Free recursive encoder detection across `.php` / `.inc` files |
| `decodesrc decode <path> -o <out> [flags]` | Decodes protected files, copies plain PHP (`--copy-plain`), optional `--php8 8.4` |
| `decodesrc version` | Prints CLI version |

---

## Enterprise & Security

- **API Documentation:** [decodesrc.com/api](https://decodesrc.com/api) · [OpenAPI 3.1 Spec](https://decodesrc.com/openapi.json)
- **Dedicated Private Instances & White-Label API:** [decodesrc.com/p/enterprise-dedicated](https://decodesrc.com/p/enterprise-dedicated)
- **Responsible Use:** Intended strictly for authorized legacy code recovery, security/malware auditing, and PHP 8 migration of software you own or are authorized to maintain.

## License

MIT — see [LICENSE](LICENSE).
