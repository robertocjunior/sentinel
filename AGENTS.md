# AGENTS.md — Agent Guidelines for `sentinel`

Follows the same QA and CyberSec engineering standards established in `navi`.
Always review [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [SECURITY.md](SECURITY.md) before auditing.

## 1. QA Checklist
- Bubble Tea value semantics: never mutate slices/maps in place without copying; discard stale async WinRM results via `opID`.
- Layout & truncation: verify narrow terminals (`width < 64` hides sidebar), no line overflow, and proper `bubblezone` click hit-testing per SSH session.
- `i18n`: no hard-coded user-visible strings; exact key and `{placeholder}` parity across `locales/en/*.json` and `locales/pt-BR/*.json`.

## 2. CyberSec Checklist
- Terminal injection: every string from WinRM, SQLite, or error messages rendered in the UI MUST pass through `ui.Sanitize`.
- Credential security: service account passwords MUST be encrypted at rest with AES-256-GCM (`internal/crypto`) and never logged or serialized in plaintext.
- Command injection: Windows service names MUST pass `winrm.ValidateServiceName` before building PowerShell scripts.
- File permissions: `master.key` and `sentinel.db` MUST be created with `0600` permissions inside `0700` directories.
