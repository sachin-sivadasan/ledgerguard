package middleware

import (
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
)

// responseWriter wraps http.ResponseWriter to capture status code and bytes written.
type responseWriter struct {
	http.ResponseWriter
	statusCode   int
	bytesWritten int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	n, err := rw.ResponseWriter.Write(b)
	rw.bytesWritten += n
	return n, err
}

// ResponseLogger logs the method, path, status, duration, and response size for each request.
func ResponseLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(rw, r)
		logging.FromContext(r.Context()).Info("request completed",
			zap.String("method", r.Method),
			// Redacted, not raw: a webhook delivery carries its credential in
			// the path (F74), and this line runs on every request.
			zap.String("path", redactWebhookToken(r.URL.Path)),
			zap.Int("status", rw.statusCode),
			zap.Duration("duration", time.Since(start).Round(time.Millisecond)),
			zap.Int("bytes", rw.bytesWritten))
	})
}
