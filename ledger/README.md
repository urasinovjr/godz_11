# Ledger

Добавлен multi-stage `Dockerfile` (`golang:1.24-alpine` -> `alpine:latest`), бинарь собирается с `CGO_ENABLED=0` и `-ldflags="-s -w"`. В `docker-compose.yml` сервис пока не запускается и используется как библиотека внутри `gateway`.

## Сборка образа

```bash
docker build -t cashcraft-ledger .
```

## Тесты

```bash
go test -race -v ./...
```
