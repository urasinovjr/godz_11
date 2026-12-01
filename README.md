# ДЗ 11. Инфраструктура. Docker и Compose

Продолжение ДЗ 10. Добавлены multi-stage `Dockerfile` для `gateway` и `ledger`, эндпоинт `GET /ping` -> `pong` и `docker-compose.yml` со связкой `db` (PostgreSQL) + `gateway`.

## Что добавлено

- `gateway/Dockerfile` — двухэтапная сборка (`golang:1.24-alpine` -> `alpine:latest`), статический бинарь (`CGO_ENABLED=0`, `-ldflags="-s -w"`), порт `8080`.
- `ledger/Dockerfile` — аналогичная двухэтапная сборка для `ledger` (в compose пока не запускается, используется как библиотека внутри `gateway`).
- `docker-compose.yml` — сервисы `db` (`postgres:16-alpine` с томом `pgdata` и healthcheck `pg_isready`) и `gateway` (зависит от `db` с `condition: service_healthy`, имеет healthcheck на `http://localhost:8080/ping`).
- В `gateway` возвращен эндпоинт `GET /ping` -> `pong`.

## Переменные окружения

| Сервис | Переменная | Значение по умолчанию | Назначение |
| :--- | :--- | :--- | :--- |
| `db` | `POSTGRES_USER` | `postgres` | Пользователь PostgreSQL |
| `db` | `POSTGRES_PASSWORD` | `postgres` | Пароль PostgreSQL |
| `db` | `POSTGRES_DB` | `cashapp` | Имя базы данных |
| `gateway` | `DATABASE_URL` | `postgres://postgres:postgres@db:5432/cashapp?sslmode=disable` | Строка подключения к БД (внутри compose хост `db`) |
| `gateway` | `REQUEST_TIMEOUT` | `2s` | Таймаут HTTP-запросов |
| `gateway` | `REDIS_ADDR` | `localhost:6379` | Опционально: адрес Redis (если недоступен, сервис работает без кеша) |

## Запуск через Docker Compose (build / run / stop)

### 1. Поднять PostgreSQL и дождаться статуса `healthy`

```bash
docker compose up -d db
docker compose ps
```

Если порт `5432` на хосте уже занят, можно задать другой, например `POSTGRES_PORT=5435 docker compose up -d db` (внутри сети compose для `gateway` база все равно доступна как `db:5432`).

### 2. Применить миграции Goose (до старта `gateway`)

Если `goose` еще не установлен:

```bash
go install github.com/pressly/goose/v3/cmd/goose@latest
```

Применить миграции к базе из compose (порт `5432` проброшен на `localhost`):

```bash
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable"
goose -dir ./ledger/migrations postgres "$DATABASE_URL" up
```

### 3. Собрать и запустить `gateway`

```bash
docker compose up -d --build gateway
docker compose ps
```

В `docker compose ps` оба сервиса (`db` и `gateway`) должны перейти в статус `healthy`.

### 4. Остановка

Остановить контейнеры (данные в томе `pgdata` сохраняются):

```bash
docker compose down
```

Остановить и удалить том с данными:

```bash
docker compose down -v
```

## Ручная сборка образов (`docker build` / `docker run`)

Сборка образа `gateway` (контекст — корень репозитория, потому что `gateway/go.mod` ссылается на `../ledger`):

```bash
docker build -f gateway/Dockerfile -t cashcraft-gateway .
```

Запуск `gateway` отдельно (например, с подключением к базе из сети compose):

```bash
docker run --rm -p 8080:8080 \
  -e DATABASE_URL="postgres://postgres:postgres@host.docker.internal:5432/cashapp?sslmode=disable" \
  cashcraft-gateway
```

Сборка образа `ledger`:

```bash
docker build -t cashcraft-ledger ./ledger
```

## Быстрые проверки через cURL

Проверка контейнера:

```bash
curl http://localhost:8080/ping
# pong
```

Бюджеты:

```bash
curl -X POST http://localhost:8080/api/budgets \
  -H "Content-Type: application/json" \
  -d '{"category":"еда","limit":1000}'

curl http://localhost:8080/api/budgets
```

Транзакции:

```bash
curl -X POST http://localhost:8080/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2026-11-01"}'

curl http://localhost:8080/api/transactions
```

Сводный отчет и пакетный импорт:

```bash
curl "http://localhost:8080/api/reports/summary?from=2026-11-01&to=2026-11-30"

curl -X POST "http://localhost:8080/api/transactions/bulk?workers=4" \
  -H "Content-Type: application/json" \
  -d '[
    {"amount":300,"category":"транспорт","description":"такси","date":"2026-11-02"},
    {"amount":700,"category":"еда","description":"ужин","date":"2026-11-02"}
  ]'
```

## Тесты

```bash
cd ledger && go test -race -v ./...
cd gateway && go test -race -v ./...
```
