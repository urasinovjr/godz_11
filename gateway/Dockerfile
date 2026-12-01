FROM golang:1.24-alpine AS builder

WORKDIR /src

COPY ledger/go.mod ledger/go.sum ./ledger/
COPY gateway/go.mod gateway/go.sum ./gateway/

WORKDIR /src/gateway
RUN go mod download

WORKDIR /src
COPY ledger/ ./ledger/
COPY gateway/ ./gateway/

WORKDIR /src/gateway
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /app/gateway .

FROM alpine:latest AS runner

WORKDIR /app
COPY --from=builder /app/gateway /app/gateway

EXPOSE 8080
CMD ["/app/gateway"]
