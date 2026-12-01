package api

import (
	"context"
	"encoding/json"
	"io"
	"ledger"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeService struct {
	budgets      map[string]ledger.Budget
	transactions []ledger.Transaction
	delay        time.Duration
}

func newFakeService() *fakeService {
	return &fakeService{
		budgets:      map[string]ledger.Budget{},
		transactions: []ledger.Transaction{},
	}
}

func (f *fakeService) SetBudget(ctx context.Context, b ledger.Budget) error {
	err := b.Validate()
	if err != nil {
		return err
	}
	f.budgets[b.Category] = b
	return nil
}

func (f *fakeService) ListBudgets(ctx context.Context) ([]ledger.Budget, error) {
	result := []ledger.Budget{}
	for _, b := range f.budgets {
		result = append(result, b)
	}
	return result, nil
}

func (f *fakeService) LoadBudgets(ctx context.Context, r io.Reader) error {
	return nil
}

func (f *fakeService) AddTransaction(ctx context.Context, tx ledger.Transaction) (ledger.Transaction, error) {
	err := tx.Validate()
	if err != nil {
		return ledger.Transaction{}, err
	}
	budget, ok := f.budgets[tx.Category]
	if ok {
		spent := 0.0
		for _, t := range f.transactions {
			if t.Category == tx.Category {
				spent = spent + t.Amount
			}
		}
		if spent+tx.Amount > budget.Limit {
			return ledger.Transaction{}, ledger.ErrBudgetExceeded
		}
	}
	tx.ID = len(f.transactions) + 1
	f.transactions = append(f.transactions, tx)
	return tx, nil
}

func (f *fakeService) ListTransactions(ctx context.Context) ([]ledger.Transaction, error) {
	result := make([]ledger.Transaction, len(f.transactions))
	copy(result, f.transactions)
	return result, nil
}

func (f *fakeService) GetReportSummary(ctx context.Context, from, to string) (ledger.ReportSummary, error) {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return ledger.ReportSummary{}, ctx.Err()
		}
	}

	byCategory := map[string]float64{}
	total := 0.0
	for _, t := range f.transactions {
		if t.Date >= from && t.Date <= to {
			byCategory[t.Category] = byCategory[t.Category] + t.Amount
			total = total + t.Amount
		}
	}
	return ledger.ReportSummary{
		From:       from,
		To:         to,
		ByCategory: byCategory,
		Total:      total,
	}, nil
}

func (f *fakeService) BulkImport(ctx context.Context, txs []ledger.Transaction, workers int) (ledger.BulkResult, error) {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return ledger.BulkResult{Errors: []ledger.BulkError{}}, ctx.Err()
		}
	}

	res := ledger.BulkResult{Errors: []ledger.BulkError{}}
	for i, tx := range txs {
		_, err := f.AddTransaction(ctx, tx)
		if err != nil {
			res.Rejected = res.Rejected + 1
			res.Errors = append(res.Errors, ledger.BulkError{
				Index: i,
				Error: err.Error(),
			})
		} else {
			res.Accepted = res.Accepted + 1
		}
	}
	return res, nil
}

func doRequest(router http.Handler, method, url, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func checkError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int) {
	if rec.Code != wantStatus {
		t.Errorf("ожидался код %d, получили %d", wantStatus, rec.Code)
	}
	if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("неправильный Content-Type: %s", rec.Header().Get("Content-Type"))
	}

	var resp ErrorResponse
	err := json.Unmarshal(rec.Body.Bytes(), &resp)
	if err != nil || resp.Error == "" {
		t.Errorf("ожидался JSON вида {\"error\":\"...\"}, получили: %s", rec.Body.String())
	}
}

func TestBudgetsAPI(t *testing.T) {
	router := NewRouter(newFakeService(), DefaultRequestTimeout)

	t.Run("create", func(t *testing.T) {
		rec := doRequest(router, "POST", "/api/budgets", `{"category":"еда","limit":5000}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("ожидался код 201, получили %d", rec.Code)
		}
		if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Errorf("неправильный Content-Type: %s", rec.Header().Get("Content-Type"))
		}

		var b BudgetResponse
		json.Unmarshal(rec.Body.Bytes(), &b)
		if b.Category != "еда" || b.Limit != 5000 {
			t.Errorf("в ответе не тот бюджет: %s", rec.Body.String())
		}
	})

	t.Run("list", func(t *testing.T) {
		rec := doRequest(router, "GET", "/api/budgets", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("ожидался код 200, получили %d", rec.Code)
		}

		var list []BudgetResponse
		json.Unmarshal(rec.Body.Bytes(), &list)
		if len(list) != 1 || list[0].Category != "еда" {
			t.Errorf("в списке должен быть бюджет на еду, получили: %s", rec.Body.String())
		}
	})

	t.Run("bad_limit", func(t *testing.T) {
		rec := doRequest(router, "POST", "/api/budgets", `{"category":"еда","limit":0}`)
		checkError(t, rec, http.StatusBadRequest)
	})
}

func TestTransactionsAPI(t *testing.T) {
	router := NewRouter(newFakeService(), DefaultRequestTimeout)

	rec := doRequest(router, "POST", "/api/budgets", `{"category":"еда","limit":1000}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("не получилось создать бюджет, код %d", rec.Code)
	}

	t.Run("ok", func(t *testing.T) {
		rec := doRequest(router, "POST", "/api/transactions", `{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("ожидался код 201, получили %d: %s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Errorf("неправильный Content-Type: %s", rec.Header().Get("Content-Type"))
		}

		var tx TransactionResponse
		json.Unmarshal(rec.Body.Bytes(), &tx)
		if tx.Amount != 450 || tx.Category != "еда" || tx.Date != "2025-09-10" {
			t.Errorf("в ответе не та транзакция: %s", rec.Body.String())
		}
	})

	t.Run("list", func(t *testing.T) {
		rec := doRequest(router, "GET", "/api/transactions", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("ожидался код 200, получили %d", rec.Code)
		}

		var list []TransactionResponse
		json.Unmarshal(rec.Body.Bytes(), &list)
		if len(list) != 1 || list[0].Description != "ланч" {
			t.Errorf("в списке должна быть одна транзакция ланч, получили: %s", rec.Body.String())
		}
	})

	t.Run("exceeded", func(t *testing.T) {
		rec := doRequest(router, "POST", "/api/transactions", `{"amount":700,"category":"еда","description":"ужин","date":"2025-09-10"}`)
		checkError(t, rec, http.StatusConflict)
		if !strings.Contains(rec.Body.String(), "budget exceeded") {
			t.Errorf("ожидалась ошибка budget exceeded, получили: %s", rec.Body.String())
		}
	})

	t.Run("bad_json", func(t *testing.T) {
		rec := doRequest(router, "POST", "/api/transactions", "это не json")
		checkError(t, rec, http.StatusBadRequest)
	})
}

func TestBulkTransactionsAPI(t *testing.T) {
	router := NewRouter(newFakeService(), DefaultRequestTimeout)
	doRequest(router, "POST", "/api/budgets", `{"category":"еда","limit":1000}`)

	t.Run("partial_success", func(t *testing.T) {
		body := `[
			{"amount":400,"category":"еда","description":"обед","date":"2026-11-01"},
			{"amount":-50,"category":"еда","description":"минус","date":"2026-11-01"},
			{"amount":700,"category":"еда","description":"ужин","date":"2026-11-02"}
		]`
		rec := doRequest(router, "POST", "/api/transactions/bulk?workers=4", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("ожидался код 200, получили %d: %s", rec.Code, rec.Body.String())
		}

		var resp BulkImportResponse
		json.Unmarshal(rec.Body.Bytes(), &resp)
		if resp.Accepted != 1 || resp.Rejected != 2 || len(resp.Errors) != 2 {
			t.Errorf("неожиданная сводка импорта: %+v", resp)
		}
	})

	t.Run("bad_workers", func(t *testing.T) {
		rec := doRequest(router, "POST", "/api/transactions/bulk?workers=0", `[]`)
		checkError(t, rec, http.StatusBadRequest)
	})

	t.Run("bad_json", func(t *testing.T) {
		rec := doRequest(router, "POST", "/api/transactions/bulk", "не массив")
		checkError(t, rec, http.StatusBadRequest)
	})

	t.Run("timeout", func(t *testing.T) {
		slowSvc := newFakeService()
		slowSvc.delay = 200 * time.Millisecond
		slowRouter := NewRouter(slowSvc, 30*time.Millisecond)

		rec := doRequest(slowRouter, "POST", "/api/transactions/bulk?workers=2", `[{"amount":100,"category":"еда","date":"2026-11-01"}]`)
		checkError(t, rec, http.StatusGatewayTimeout)
	})
}

func TestReportSummaryAPI(t *testing.T) {
	router := NewRouter(newFakeService(), DefaultRequestTimeout)

	t.Run("missing_params", func(t *testing.T) {
		rec := doRequest(router, "GET", "/api/reports/summary", "")
		checkError(t, rec, http.StatusBadRequest)
	})

	t.Run("wrong_date_format", func(t *testing.T) {
		rec := doRequest(router, "GET", "/api/reports/summary?from=01-11-2026&to=2026-11-30", "")
		checkError(t, rec, http.StatusBadRequest)
	})

	t.Run("from_after_to", func(t *testing.T) {
		rec := doRequest(router, "GET", "/api/reports/summary?from=2026-12-01&to=2026-11-01", "")
		checkError(t, rec, http.StatusBadRequest)
	})

	t.Run("ok", func(t *testing.T) {
		doRequest(router, "POST", "/api/transactions", `{"amount":400,"category":"еда","description":"обед","date":"2026-11-05"}`)
		doRequest(router, "POST", "/api/transactions", `{"amount":250,"category":"транспорт","description":"такси","date":"2026-11-10"}`)
		doRequest(router, "POST", "/api/transactions", `{"amount":1000,"category":"еда","description":"старое","date":"2026-10-01"}`)

		rec := doRequest(router, "GET", "/api/reports/summary?from=2026-11-01&to=2026-11-30", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("ожидался код 200, получили %d: %s", rec.Code, rec.Body.String())
		}

		var report ReportResponse
		json.Unmarshal(rec.Body.Bytes(), &report)
		if report.Total != 650 {
			t.Errorf("ожидалась сумма 650, получили %.2f", report.Total)
		}
		if report.ByCategory["еда"] != 400 || report.ByCategory["транспорт"] != 250 {
			t.Errorf("неправильные суммы по категориям: %v", report.ByCategory)
		}
	})
}

func TestPing(t *testing.T) {
	router := NewRouter(newFakeService(), DefaultRequestTimeout)

	rec := doRequest(router, "GET", "/ping", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("ожидался код 200, получили %d", rec.Code)
	}
	if rec.Body.String() != "pong" {
		t.Errorf("ожидали pong, получили %q", rec.Body.String())
	}
}

func TestTimeoutMiddleware(t *testing.T) {
	svc := newFakeService()
	svc.delay = 200 * time.Millisecond
	router := NewRouter(svc, 30*time.Millisecond)

	rec := doRequest(router, "GET", "/api/reports/summary?from=2026-11-01&to=2026-11-30", "")
	checkError(t, rec, http.StatusGatewayTimeout)
}
