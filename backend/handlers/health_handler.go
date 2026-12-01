package handlers

import (
	"context"
	"net/http"
	"sync"
	"time"

	apperrors "github.com/wyrdcoin/backend/internal/errors"
)

const healthCheckTimeout = 2 * time.Second

// NewHealthHandler reports whether SQLite and Nano RPC are reachable. Both
// checks must honor context cancellation. Responses omit dependency errors.
func NewHealthHandler(checkDatabase, checkNano func(context.Context) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		base := BaseHandler{}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			base.WriteError(w, apperrors.New("method not allowed", http.StatusMethodNotAllowed))
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
		defer cancel()
		result := struct {
			Status   string `json:"status"`
			Database string `json:"database"`
			Node     string `json:"node"`
		}{Status: "ok"}
		var wg sync.WaitGroup
		wg.Go(func() { result.Database = dependencyStatus(ctx, checkDatabase) })
		wg.Go(func() { result.Node = dependencyStatus(ctx, checkNano) })
		wg.Wait()

		code := http.StatusOK
		if result.Database != "ok" || result.Node != "ok" {
			result.Status = "unavailable"
			code = http.StatusServiceUnavailable
		}
		base.WriteJSON(w, code, result)
	})
}

func dependencyStatus(ctx context.Context, check func(context.Context) error) string {
	if check == nil || check(ctx) != nil {
		return "unavailable"
	}
	return "ok"
}
