package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/junkerderprovinz/trialyard/testbank/web"
)

type bankView struct {
	Domain     string    `json:"domain"`
	Scheme     string    `json:"scheme"`
	MaxAge     int64     `json:"maxAge"`
	SweepEvery int64     `json:"sweepEvery"`
	Now        time.Time `json:"now"`
	Previews   []Preview `json:"previews"`
	Log        []string  `json:"log"`
	Engine     string    `json:"engine,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, errNotFound) {
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func (b *Bank) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/bank", func(w http.ResponseWriter, r *http.Request) {
		v := bankView{
			Domain:     b.cfg.Domain,
			Scheme:     b.cfg.Scheme,
			MaxAge:     int64(b.cfg.MaxAge.Seconds()),
			SweepEvery: int64(sweepEvery.Seconds()),
			Now:        time.Now(),
			Previews:   []Preview{},
			Log:        tail(b.cfg.Log, 40),
		}
		if list, err := b.List(); err != nil {
			v.Engine = err.Error()
		} else {
			v.Previews = list
		}
		writeJSON(w, http.StatusOK, v)
	})
	action := func(do func(name string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if err := do(r.PathValue("name")); err != nil {
				writeError(w, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}
	mux.HandleFunc("POST /api/previews/{name}/keep", action(func(n string) error { return b.Keep(n, true, "web") }))
	mux.HandleFunc("POST /api/previews/{name}/unkeep", action(func(n string) error { return b.Keep(n, false, "web") }))
	mux.HandleFunc("POST /api/previews/{name}/restart", action(func(n string) error { return b.Restart(n, "web") }))
	mux.HandleFunc("DELETE /api/previews/{name}", action(func(n string) error { return b.Remove(n, "web") }))
	mux.Handle("GET /", http.FileServerFS(web.Files()))

	// There is no sign-in, so a page on another site must not be able to make
	// the browser remove previews.
	return http.NewCrossOriginProtection().Handler(mux)
}

func (b *Bank) Serve() error {
	srv := &http.Server{
		Addr:              ":" + b.cfg.UIPort,
		Handler:           b.handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.ListenAndServe()
}
