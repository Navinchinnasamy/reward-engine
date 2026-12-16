package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

type ctxKey int

const (
	keyRequestID ctxKey = iota
	keyActor
)

type role int

const (
	roleClient role = iota
	roleAdmin
)

func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" || len(id) > 64 {
			b := make([]byte, 8)
			rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), keyRequestID, id)))
	})
}

func requestIDOf(r *http.Request) string {
	id, _ := r.Context().Value(keyRequestID).(string)
	return id
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.Log.Error("panic", "request_id", requestIDOf(r), "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				writeError(w, r, http.StatusInternalServerError, "internal", "something went wrong; the request id is in X-Request-Id")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) { r.status = code; r.ResponseWriter.WriteHeader(code) }

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		d := time.Since(start)
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		if s.Metrics != nil {
			s.Metrics.ObserveHTTP(route, r.Method, rec.status, d)
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || rec.status >= 500 {
			lvl := s.Log.Debug
			if rec.status >= 500 {
				lvl = s.Log.Error
			} else if r.Method != http.MethodGet && r.URL.Path != "/api/v1/evaluate" {
				lvl = s.Log.Info
			}
			lvl("http", "request_id", requestIDOf(r), "method", r.Method, "route", route, "status", rec.status, "ms", float64(d.Microseconds())/1000)
		}
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (slices.Contains(s.CORSOrigins, origin) || slices.Contains(s.CORSOrigins, "*")) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key, Authorization, X-User, X-Request-Id")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// auth checks the API key and records the acting user (X-User) for the audit trail.
func (s *Server) auth(need role, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor := strings.TrimSpace(r.Header.Get("X-User"))
		if len(actor) > 64 {
			actor = actor[:64]
		}
		if s.Security.Enabled {
			key := r.Header.Get("X-API-Key")
			if key == "" {
				key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			}
			isAdmin := matchKey(key, s.Security.AdminKeys)
			isClient := matchKey(key, s.Security.ClientKeys)
			switch {
			case key == "" || (!isAdmin && !isClient):
				writeError(w, r, http.StatusUnauthorized, "unauthorized", "a valid X-API-Key header is required")
				return
			case need == roleAdmin && !isAdmin:
				writeError(w, r, http.StatusForbidden, "forbidden", "this key can only evaluate and reverse transactions")
				return
			}
			if actor == "" {
				if isAdmin {
					actor = "admin"
				} else {
					actor = "client"
				}
			}
		}
		if actor == "" {
			actor = "anonymous"
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), keyActor, actor)))
	})
}

func matchKey(key string, keys []string) bool {
	if key == "" {
		return false
	}
	ok := false
	for _, k := range keys {
		if subtle.ConstantTimeCompare([]byte(key), []byte(k)) == 1 {
			ok = true
		}
	}
	return ok
}

func actorOf(r *http.Request) string {
	a, _ := r.Context().Value(keyActor).(string)
	return a
}
