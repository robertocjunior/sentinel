# Architecture

`sentinel` follows the same architecture and conventions as `navi`: a [Bubble Tea](https://github.com/charmbracelet/bubbletea) application (Elm architecture: `Model` → `Update(msg)` → `View()`), styled with Lip Gloss, using [bubblezone](https://github.com/lrstanley/bubblezone) for mouse hit-testing (isolated per SSH session via `zone.New()`), served over an embedded Go SSH server ([Wish](https://github.com/charmbracelet/wish)).

## Packages

| Package | Responsibility |
|---|---|
| `main` | Startup: config, i18n, AES-256-GCM key, SQLite store, Wish SSH server |
| `internal/config` | Environment configuration and data paths |
| `internal/crypto` | Authenticated AES-256-GCM encryption and `0600` master key management |
| `internal/store` | SQLite persistence for servers (encrypted passwords) and audit logs |
| `internal/winrm` | WinRM client (`Get-Service`, `Start-Service`, `Stop-Service`, `Restart-Service`) |
| `internal/ui` | `navi`-aligned color palette, `Sanitize` and `Truncate` |
| `internal/i18n` | Embedded translation catalogs (`en`, `pt-BR`) with `{placeholder}` formatting |
| `internal/app` | Root Bubble Tea model, first-run server setup form, service control UI and modals |
| `locales` | Embedded JSON translation files (`locales/<lang>/*.json`) |
