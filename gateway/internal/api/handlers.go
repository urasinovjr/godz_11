package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"ledger"
	"log"
	"net/http"
	"strconv"
	"time"
)

type Handler struct {
	svc ledger.Service
}

func NewHandler(svc ledger.Service) *Handler {
	return &Handler{svc: svc}
}

func NewRouter(svc ledger.Service, timeout time.Duration) http.Handler {
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	h := NewHandler(svc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", ping)
	mux.HandleFunc("POST /api/transactions", h.createTransaction)
	mux.HandleFunc("POST /api/transactions/bulk", h.bulkCreateTransactions)
	mux.HandleFunc("GET /api/transactions", h.listTransactions)
	mux.HandleFunc("POST /api/budgets", h.createBudget)
	mux.HandleFunc("GET /api/budgets", h.listBudgets)
	mux.HandleFunc("GET /api/reports/summary", h.reportSummary)
	mux.HandleFunc("/", notFound)
	return Timeout(timeout, mux)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, ErrorResponse{Error: message})
}

func isTimeoutError(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	return ctx.Err() != nil
}

func (h *Handler) createTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "неправильный JSON в запросе")
		return
	}

	tx := toTransaction(req)
	err = tx.Validate()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	created, err := h.svc.AddTransaction(r.Context(), tx)
	if err == ledger.ErrBudgetExceeded {
		writeError(w, http.StatusConflict, "budget exceeded")
		return
	}
	if err != nil {
		if isTimeoutError(r.Context(), err) {
			writeError(w, http.StatusGatewayTimeout, "превышено время ожидания запроса")
			return
		}
		log.Println("ошибка при добавлении транзакции:", err)
		writeError(w, http.StatusInternalServerError, "внутренняя ошибка сервера")
		return
	}

	writeJSON(w, http.StatusCreated, toTransactionResponse(created))
}

func (h *Handler) bulkCreateTransactions(w http.ResponseWriter, r *http.Request) {
	workers := 0
	rawWorkers := r.URL.Query().Get("workers")
	if rawWorkers != "" {
		n, err := strconv.Atoi(rawWorkers)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "параметр workers должен быть положительным числом")
			return
		}
		workers = n
	}

	var req []CreateTransactionRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "неправильный JSON в запросе")
		return
	}

	txs := make([]ledger.Transaction, 0, len(req))
	for _, item := range req {
		txs = append(txs, toTransaction(item))
	}

	res, err := h.svc.BulkImport(r.Context(), txs, workers)
	if err != nil {
		if isTimeoutError(r.Context(), err) {
			writeError(w, http.StatusGatewayTimeout, "превышено время ожидания запроса")
			return
		}
		log.Println("ошибка при пакетном импорте транзакций:", err)
		writeError(w, http.StatusInternalServerError, "внутренняя ошибка сервера")
		return
	}

	writeJSON(w, http.StatusOK, toBulkImportResponse(res))
}

func (h *Handler) listTransactions(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.ListTransactions(r.Context())
	if err != nil {
		if isTimeoutError(r.Context(), err) {
			writeError(w, http.StatusGatewayTimeout, "превышено время ожидания запроса")
			return
		}
		log.Println("ошибка при чтении транзакций:", err)
		writeError(w, http.StatusInternalServerError, "внутренняя ошибка сервера")
		return
	}

	result := []TransactionResponse{}
	for _, tx := range list {
		result = append(result, toTransactionResponse(tx))
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) createBudget(w http.ResponseWriter, r *http.Request) {
	var req CreateBudgetRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "неправильный JSON в запросе")
		return
	}

	b := toBudget(req)
	err = b.Validate()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	err = h.svc.SetBudget(r.Context(), b)
	if err != nil {
		if isTimeoutError(r.Context(), err) {
			writeError(w, http.StatusGatewayTimeout, "превышено время ожидания запроса")
			return
		}
		log.Println("ошибка при сохранении бюджета:", err)
		writeError(w, http.StatusInternalServerError, "внутренняя ошибка сервера")
		return
	}

	writeJSON(w, http.StatusCreated, toBudgetResponse(b))
}

func (h *Handler) listBudgets(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.ListBudgets(r.Context())
	if err != nil {
		if isTimeoutError(r.Context(), err) {
			writeError(w, http.StatusGatewayTimeout, "превышено время ожидания запроса")
			return
		}
		log.Println("ошибка при чтении бюджетов:", err)
		writeError(w, http.StatusInternalServerError, "внутренняя ошибка сервера")
		return
	}

	result := []BudgetResponse{}
	for _, b := range list {
		result = append(result, toBudgetResponse(b))
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) reportSummary(w http.ResponseWriter, r *http.Request) {
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	fromTime, errFrom := time.Parse("2006-01-02", from)
	toTime, errTo := time.Parse("2006-01-02", to)
	if errFrom != nil || errTo != nil {
		writeError(w, http.StatusBadRequest, "нужны параметры from и to в формате YYYY-MM-DD")
		return
	}
	if fromTime.After(toTime) {
		writeError(w, http.StatusBadRequest, "дата from не может быть позже to")
		return
	}

	report, err := h.svc.GetReportSummary(r.Context(), from, to)
	if err != nil {
		if isTimeoutError(r.Context(), err) {
			writeError(w, http.StatusGatewayTimeout, "превышено время ожидания запроса")
			return
		}
		log.Println("ошибка при построении отчета:", err)
		writeError(w, http.StatusInternalServerError, "внутренняя ошибка сервера")
		return
	}
	writeJSON(w, http.StatusOK, toReportResponse(report))
}

func ping(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "pong")
}

func notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}
