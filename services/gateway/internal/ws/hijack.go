package ws

import (
	"bufio"
	"net"
	"net/http"
	"time"
)

// ClearDeadlinesOnHijack removes the HTTP server read and write deadlines
// after a websocket upgrade. coder/websocket hijacks the connection and does
// not clear those deadlines, so a 15s server timeout would otherwise drop the stream.
func ClearDeadlinesOnHijack(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(deadlineWriter{ResponseWriter: w}, r)
	})
}

type deadlineWriter struct {
	http.ResponseWriter
}

func (w deadlineWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w deadlineWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, buf, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, buf, nil
}
