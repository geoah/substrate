// Command substrate-apps serves the Substrate Apps web build. The browser
// speaks directly to the substrate its owner chooses.
package main

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// The Vite plugin writes the same client document as for a static deployment.
// Only its origin changes at startup. Never derive it from a request header.
func clientDocument(site string, template []byte) ([]byte, error) {
	u, err := url.Parse(site)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		site != "https://"+u.Host+"/" || u.String() != site {
		return nil, errors.New("set SUBSTRATE_WEB_URL to the public HTTPS root of Substrate Apps, e.g. https://apps.example.com/")
	}
	const base = "https://apps.invalid/"
	if !bytes.Contains(template, []byte(base)) {
		return nil, errors.New("missing Apps URL in client document")
	}
	return bytes.ReplaceAll(template, []byte(base), []byte(site)), nil
}

func handler(client []byte) http.Handler {
	files := http.FileServer(http.Dir("/web"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /client.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(client)
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		// The scratch image has no system MIME database.
		if r.URL.Path == "/manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src https: http://127.0.0.1:* http://localhost:*; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		mux.ServeHTTP(w, r)
	})
}

func main() {
	if err := run(); err != nil {
		slog.Error("serving Substrate Apps", "error", err)
		os.Exit(1)
	}
}

func run() error {
	template, err := os.ReadFile("/client.json")
	if err != nil {
		return err
	}
	client, err := clientDocument(os.Getenv("SUBSTRATE_WEB_URL"), template)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              ":8080",
		Handler:           handler(client),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      time.Minute,
		IdleTimeout:       time.Minute,
	}
	return server.ListenAndServe()
}
