package api

import (
	"compress/gzip"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
)

const (
	// jsonGzipMin is the smallest JSON reply compressed. Below it the reply
	// and its headers share one TCP segment either way, so gzip spends CPU
	// and saves no round trip.
	jsonGzipMin = 1024
	// jsonGzipLevel is BestSpeed: on the kind registry (343 KB) it gives
	// 83 KB in about 2 ms where level 5 gives 71 KB in about 3 ms, and a list
	// of 500 records 96 KB in 1.7 ms against 88 KB in 3.9 ms. The reads it
	// compresses are the console's hottest, so the CPU is paid on every page
	// load, and the bytes level 5 saves on top are a fifth of what level 1
	// already saved.
	jsonGzipLevel = gzip.BestSpeed
)

// jsonGzipWriters holds the compressors between replies: one costs about
// 800 KB of state to allocate and a reset is free.
var jsonGzipWriters = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(nil, jsonGzipLevel)
	return zw
}}

// compressJSON lets writeJSON gzip a route's JSON reply for a client that
// accepts it. It is an allowlist, not middleware over the API: it sits only
// on the bulk record reads, whose replies carry no secret (a secret reads as
// `<redacted>` on every answer), so reflected text beside one cannot be
// measured through the compressed length. A route that hands back a
// credential (the noStore routes) never takes it. Nothing but writeJSON
// compresses: the tail (`watch=1`), which this route also serves, writes and
// flushes through the wrapper untouched.
func compressJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Both answers carry Vary, so a shared cache never hands the
		// compressed body to a client that did not ask for it.
		w.Header().Add("Vary", "Accept-Encoding")
		if r.Method != http.MethodGet || !acceptsGzip(strings.Join(r.Header.Values("Accept-Encoding"), ",")) {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(&gzipJSONWriter{ResponseWriter: w}, r)
	})
}

// gzipJSONWriter marks a response whose JSON writeJSON may compress. Every
// write that is not writeJSON's passes through as it is.
type gzipJSONWriter struct{ http.ResponseWriter }

// Flush keeps a streaming handler behind the wrapper streaming: the tail
// asserts http.Flusher on the writer it is handed.
func (w *gzipJSONWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the connection's deadlines.
func (w *gzipJSONWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// writeJSON encodes v and sends it gzipped when it reaches jsonGzipMin. The
// encoder hands its whole output to one Write, so the decision is made on
// the full reply and the compressed body streams to the connection.
func (w *gzipJSONWriter) writeJSON(status int, v any) {
	lw := &lazyGzip{w: w.ResponseWriter, status: status}
	// close runs on an encode error too, so the status is sent as it is
	// without the wrapper.
	err := json.NewEncoder(lw).Encode(v)
	if cerr := lw.close(); err == nil {
		err = cerr
	}
	if err != nil {
		slog.Debug("write response", "error", err)
	}
}

// lazyGzip holds the status until the first write says whether the body is
// worth compressing.
type lazyGzip struct {
	w      http.ResponseWriter
	status int
	zw     *gzip.Writer
	plain  bool
}

func (l *lazyGzip) Write(p []byte) (int, error) {
	// Named here as well as in writeJSON, beside the bytes it describes: a
	// browser must never read record text as HTML.
	l.w.Header().Set("Content-Type", "application/json")
	switch {
	case l.zw != nil:
		return l.zw.Write(p)
	case l.plain:
		return l.w.Write(p)
	case len(p) < jsonGzipMin:
		l.plain = true
		l.w.WriteHeader(l.status)
		return l.w.Write(p)
	}
	h := l.w.Header()
	h.Set("Content-Encoding", "gzip")
	// The length of the JSON is not the length of what is sent.
	h.Del("Content-Length")
	l.w.WriteHeader(l.status)
	zw := jsonGzipWriters.Get().(*gzip.Writer)
	zw.Reset(l.w)
	l.zw = zw
	return zw.Write(p)
}

// close ends the gzip stream and returns the compressor. A compressor whose
// connection failed mid-write is still reusable: Reset discards its state.
func (l *lazyGzip) close() error {
	if l.zw == nil {
		if !l.plain {
			l.w.WriteHeader(l.status)
		}
		return nil
	}
	err := l.zw.Close()
	l.zw.Reset(nil)
	jsonGzipWriters.Put(l.zw)
	l.zw = nil
	return err
}
