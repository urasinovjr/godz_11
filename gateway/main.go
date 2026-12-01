package main

import (
	"context"
	"fmt"
	"gateway/internal/api"
	"ledger"
	"log"
	"net/http"
	"os"
	"time"
)

func requestTimeout() time.Duration {
	raw := os.Getenv("REQUEST_TIMEOUT")
	if raw == "" {
		return api.DefaultRequestTimeout
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		log.Println("Неправильный REQUEST_TIMEOUT, берем значение по умолчанию:", api.DefaultRequestTimeout)
		return api.DefaultRequestTimeout
	}
	return d
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	svc, closeFn, err := ledger.New(ctx)
	if err != nil {
		log.Println("Ошибка! Не удалось запустить сервис:", err)
		os.Exit(1)
	}
	defer closeFn()

	timeout := requestTimeout()
	fmt.Println("Gateway запущен на порту 8080, таймаут запросов:", timeout)
	err = http.ListenAndServe(":8080", api.Logging(api.NewRouter(svc, timeout)))
	if err != nil {
		fmt.Println("Ошибка! Не удалось запустить сервер:", err)
	}
}
