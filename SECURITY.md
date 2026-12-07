# Security Policy

## Threat Model & Hardening
1. **Credentials at rest:** Windows service account passwords are encrypted using **AES-256-GCM** (`internal/crypto`) with a 256-bit master key (`SENTINEL_MASTER_KEY` or auto-generated `master.key` with mode `0600`).
2. **PowerShell injection prevention:** Every service name is strictly validated against an allowlist regex (`^[A-Za-z0-9._\-$ ]{1,256}$`) and single-quote escaped before executing `Start-Service` / `Stop-Service` / `Restart-Service`.
3. **Terminal injection prevention:** All untrusted strings (service names, descriptions, WinRM stderr) pass through `ui.Sanitize` to strip ANSI/OSC/CSI control sequences and Unicode Bidi overrides.
4. **SSH isolation:** `sentinel` uses an embedded Go SSH server (`Wish`) with no OS shell (`/bin/sh`), no SFTP/SCP, and no port forwarding.
5. **Audit trail:** Service control actions are recorded in SQLite (`audit_log`).
