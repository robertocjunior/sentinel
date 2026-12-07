# sentinel

Sistema de controle de serviços **Windows Server** via **WinRM**, acessível diretamente pelo terminal via **SSH embutido** (sem instalar nada nos PCs clientes).

Construído em **Go** seguindo a mesma arquitetura técnica do [`navi`](https://github.com/robertocjunior/navi) (Bubble Tea, `bubblezone`, Lip Gloss, `i18n` embarcado, `ui.Sanitize` e testes automatizados).

---

## Recursos

- **Primeiro acesso direto (sem login):** ao conectar pela primeira vez, abre a tela para cadastrar o servidor Windows (IP/Host, Porta WinRM, `DOMINIO\usuario` e senha).
- **Armazenamento seguro:** senhas da conta de serviço são criptografadas em repouso com **AES-256-GCM** (`internal/crypto`) e chave mestra com permissão `0600`.
- **Controle completo via WinRM:** consultar estado dos serviços (`Get-Service`), **Ligar**, **Desligar** e **Reiniciar** com modal de confirmação e filtro instantâneo (`/`).
- **Mouse + Teclado:** navegação clicável com `bubblezone` isolado por sessão SSH (multiusuário simultâneo).
- **Auditoria:** todas as ações ficam registradas no SQLite (`/data/sentinel.db`).

---

## Como rodar (Docker Compose)

```bash
curl -O https://raw.githubusercontent.com/robertocjunior/sentinel/main/docker-compose.yml
docker compose up -d
```

Conecte de qualquer terminal:
```bash
ssh <IP-DO-SERVIDOR> -p 2222
```

> Para mudar a porta no host: `SSH_HOST_PORT=2225 docker compose up -d`

---

## Pré-requisito no Windows Server alvo (WinRM)

No Windows Server que será gerenciado, habilite o WinRM (PowerShell como Administrador):

```powershell
Enable-PSRemoting -Force
winrm quickconfig -q
```

Certifique-se de que a porta **5985** (HTTP) ou **5986** (HTTPS) esteja liberada no firewall do Windows apenas para o IP onde o `sentinel` está rodando.

---

## Desenvolvimento e Testes

```bash
go test -count=1 ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -o sentinel .
```
