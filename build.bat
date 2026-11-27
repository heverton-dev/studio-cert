@echo off
echo Compilando Studio Cert (Go 1.22+, zero dependencias)...
set CGO_ENABLED=0
go build -trimpath -ldflags="-s -w" -o studio-cert.exe .
if %errorlevel% neq 0 exit /b %errorlevel%
echo Binario gerado em .\studio-cert.exe
echo Para rodar localmente: set DATA_DIR=.\data && set APP_URL=http://localhost:8080 && studio-cert.exe
