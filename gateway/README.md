# Gateway

Добавлен multi-stage `Dockerfile` (`golang:1.24-alpine` -> `alpine:latest`) и эндпоинт `GET /ping` -> `pong` для проверки контейнера и healthcheck в Docker Compose.

## Сборка образа

Из корня репозитория (контекст `.`, чтобы подтянулся локальный модуль `ledger`):

```bash
docker build -f gateway/Dockerfile -t cashcraft-gateway .
```

## Запуск через Compose и локально

Подробный порядок запуска с PostgreSQL и миграциями — в [../README.md](../README.md).

## Тесты

```bash
go test -race -v ./...
```
