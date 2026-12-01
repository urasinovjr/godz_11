package domain

type ReportSummary struct {
	From       string             `json:"from"`
	To         string             `json:"to"`
	ByCategory map[string]float64 `json:"by_category"`
	Total      float64            `json:"total"`
}
