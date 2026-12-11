package middleware

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/wyrdcoin/backend/internal/logging"
)

// LogRequests logs completed requests as key=value fields using the configured
// backend logger. It records the ServeMux route pattern, not the raw URL, and
// omits headers and bodies so credentials and account IDs are not logged.
// Wrap the mux (and any middleware whose responses should be logged).
func LogRequests(logger *logging.Logger, next http.Handler) http.Handler {
	return logRequests(logger, next, time.Now)
}

func logRequests(logger *logging.Logger, next http.Handler, now func() time.Time) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := now()
		response := &loggedResponse{ResponseWriter: w}
		next.ServeHTTP(response, r)

		status := response.status
		if status == 0 {
			status = http.StatusOK
		}
		route := r.Pattern
		if route == "" {
			route = "<unmatched>"
		}
		logger.Info("event=http_request method=%q route=%q status=%d duration_us=%d",
			r.Method, route, status, now().Sub(start).Microseconds())
	})
}

type loggedResponse struct {
	http.ResponseWriter
	status   int
	hijacked bool
}

func (w *loggedResponse) WriteHeader(status int) {
	w.ResponseWriter.WriteHeader(status)
	// A 1xx response does not commit the final status, except for a switch
	// of protocols. Once committed, subsequent writes cannot change it.
	if w.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		w.status = status
	}
}

func (w *loggedResponse) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return n, err
}

// Unwrap preserves access to the underlying writer via http.ResponseController.
func (w *loggedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush preserves http.Flusher for streaming handlers such as server-sent
// events. FlushError uses ResponseController so wrapped writers can still
// expose the underlying implementation through Unwrap.
func (w *loggedResponse) Flush() { _ = w.FlushError() }

// Hijack supports protocol upgrades such as WebSockets. The upgrade response
// is written directly on the hijacked connection, so the request is recorded
// as a protocol switch.
func (w *loggedResponse) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("response writer does not support hijacking")
	}
	conn, reader, err := hijacker.Hijack()
	if err != nil {
		return nil, nil, err
	}
	w.hijacked = true
	if w.status == 0 {
		w.status = http.StatusSwitchingProtocols
	}
	return conn, reader, nil
}

func (w *loggedResponse) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if w.status == 0 && !errors.Is(err, http.ErrNotSupported) {
		w.status = http.StatusOK
	}
	return err
}
