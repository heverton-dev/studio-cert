# syntax=docker/dockerfile:1
FROM golang:1.22-alpine AS builder

WORKDIR /src
COPY go.mod ./
COPY main.go ./
COPY web ./web

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/studio-cert .

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata wget

ENV TZ=America/Sao_Paulo \
    PORT=8080 \
    DATA_DIR=/data

WORKDIR /app
COPY --from=builder /out/studio-cert /app/studio-cert

RUN mkdir -p /data

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/health || exit 1

ENTRYPOINT ["/app/studio-cert"]
