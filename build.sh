#!/usr/bin/env bash
set -euo pipefail

echo "Compilando Studio Cert (Go 1.22+, zero dependências)..."
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o studio-cert .
echo "Binário gerado em ./studio-cert"
echo "Para rodar localmente: DATA_DIR=./data APP_URL=http://localhost:8080 ./studio-cert"
