# Studio Cert — Guia de Instalação (Docker Swarm + Traefik)

Emissor e validador profissional de certificados da **Conexão Implantes** (Go 1.22+ sem dependências externas, Kraften Design System V4 `#F88BC4`).

## 1. DNS na Cloudflare

Crie um registro **CNAME** na zona `vpsconexao.org`:
- **Tipo:** `CNAME`
- **Nome:** `cert`
- **Destino:** `server.vpsconexao.org`
- **Proxy:** ativado (laranja) ou DNS only, conforme seu padrão Traefik/Let's Encrypt.

## 2. Primeira instalação na VPS

Envie o arquivo `studio-cert.zip` para `/root` e execute:

```bash
cd /root && unzip -o studio-cert.zip && cd /root/studio-cert && cp .env.example .env && nano .env && docker build --no-cache -t studio-cert:latest . && set -a && source .env && set +a && docker stack deploy -c docker-stack.yml studio-cert
```

No `.env`, ajuste principalmente:
- `DOMAIN=cert.vpsconexao.org`
- `ADMIN_USER` e `ADMIN_PASS`
- `GEMINI_API_KEY` (Google AI Studio) e/ou `OPENAI_API_KEY` para gerar backgrounds minimalistas com IA
- `WHATSAPP_API_URL`, `WHATSAPP_API_KEY` e `WHATSAPP_INSTANCE` (opcional, para envio automático do PDF/ZIP anexado via Evolution API)

## 3. Atualizações futuras

```bash
cd /root && unzip -o studio-cert.zip && cd /root/studio-cert && docker build --no-cache -t studio-cert:latest . && docker service update --force studio-cert_studio-cert
```

## 4. Verificação rápida

```bash
docker service ls | grep studio-cert
docker service logs -f studio-cert_studio-cert
```

Acesse `https://cert.vpsconexao.org` e faça login com o `ADMIN_USER` e `ADMIN_PASS` definidos no `.env`.

### Rotas públicas (sem login)
- `https://cert.vpsconexao.org/c/{codigo}` — Portal do aluno (visualização, download PDF e botão de validação)
- `https://cert.vpsconexao.org/v/{codigo}` — Validador oficial (destino direto do QR Code com hash SHA-256)
- `https://cert.vpsconexao.org/validar` — Consulta manual por código ou hash SHA-256
- `https://cert.vpsconexao.org/health` — Healthcheck do container

## 5. Primeiro acesso

Na primeira inicialização (com `/data` vazio), o sistema já cria automaticamente a turma de exemplo real do **Dr. Alexander Salvoni — Credenciamento em Reabilitação Oral com Implantes Zigomáticos e Pterigoideos** com os **11 alunos** prontos, códigos únicos e hashes `SHA-256`.
