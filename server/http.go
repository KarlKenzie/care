// http.go — ang web server mismo: pagpadala sa mga file (HTML/CSS/JS), pagtubag og JSON, ug seguridad sa headers.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Content-Security-Policy — ang browser dili mo-load og script gikan sa ubang site.
const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; " +
	"font-src https://fonts.gstatic.com; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"

// ang unang folder/file nga pwede ma-open sa browser (ang uban, 404)
var staticTop = map[string]bool{"index.html": true, "css": true, "js": true, "assets": true, "admin": true}

var mimeTypes = map[string]string{
	".js": "application/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".html": "text/html; charset=utf-8",
	".jpg": "image/jpeg", ".png": "image/png", ".svg": "image/svg+xml", ".ico": "image/x-icon",
}

var idemKeyRe = regexp.MustCompile(`^[A-Za-z0-9_\-]{8,100}$`)

// setSecurityHeaders — mga header nga makapugong sa kasagarang pag-atake.
func setSecurityHeaders(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", csp)
	if cfg.TrustProxy && r.Header.Get("X-Forwarded-Proto") == "https" {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

// writeJSON — ipadala ang JSON nga tubag.
func writeJSON(w http.ResponseWriter, r *http.Request, status int, payload any, cookies []string, extra map[string]string) {
	data, err := json.Marshal(payload)
	if err != nil {
		status = 500
		data = []byte(`{"error":"Something went wrong on the server."}`)
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Cache-Control", "no-store")
	for _, c := range cookies {
		h.Add("Set-Cookie", c)
	}
	for k, v := range extra {
		h.Set(k, v)
	}
	setSecurityHeaders(w, r)
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		w.Write(data)
	}
}

// parseJSON — basahon ang JSON; ang numero gipabilin isip json.Number aron dili mausab ang porma.
func parseJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("extra data after JSON")
	}
	return v, nil
}

// handleRequest — ang unang tigdawat sa matag request: /api/... = API, ang uban = mga file sa website.
func handleRequest(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		handleAPI(w, r)
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		serveStatic(w, r)
		return
	}
	writeJSON(w, r, 405, map[string]any{"error": "Method not allowed."}, nil, nil)
}

// handleAPI — basahon ang request, ipadagan ang husto nga API function, ug ipadala ang tubag.
func handleAPI(w http.ResponseWriter, r *http.Request) {
	ctx := &Ctx{W: w, R: r, Body: map[string]any{}}

	// Kung naay wala damha nga sayop sa code, ayaw pagpalumpag sa server; 500 ra ang ihatag.
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("PANIC: %v", rec)
			respondError(ctx, errors.New("panic"))
		}
	}()

	if r.Method != http.MethodGet {
		// CSRF: ang browser dili makadugang sa kini nga header sa cross-site form, ug ang cross-site fetch
		// nanginahanglan og CORS preflight nga dili gayud natong gitugotan.
		if r.Header.Get("X-CARE") != "1" {
			writeJSON(w, r, 403, map[string]any{"error": "Blocked request."}, nil, nil)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host {
				writeJSON(w, r, 403, map[string]any{"error": "Blocked request."}, nil, nil)
				return
			}
		}
		if r.ContentLength > maxBody {
			writeJSON(w, r, 413, map[string]any{"error": "Request too large."}, nil, nil)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil || len(data) > maxBody {
			writeJSON(w, r, 413, map[string]any{"error": "Request too large."}, nil, nil)
			return
		}
		if len(data) > 0 {
			parsed, err := parseJSON(data)
			if err != nil {
				writeJSON(w, r, 400, map[string]any{"error": "Invalid request."}, nil, nil)
				return
			}
			ctx.RawBody = parsed
			if m, ok := parsed.(map[string]any); ok {
				ctx.Body = m
			}
		}
	}

	if key := strings.TrimSpace(r.Header.Get("Idempotency-Key")); idemKeyRe.MatchString(key) {
		ctx.IdemKey = key
	}

	status, payload, err := dispatch(ctx, r.Method, r.URL.Path)
	if err != nil {
		respondError(ctx, err)
		return
	}
	var extra map[string]string
	if ctx.Replay {
		extra = map[string]string{"Idempotent-Replay": "true"}
	}
	writeJSON(w, r, status, payload, ctx.cookies, extra)
}

// serveStatic — ipadala ang mga file sa website (index.html, css, js, assets, admin).
func serveStatic(w http.ResponseWriter, r *http.Request) {
	notFound := func() {
		writeJSON(w, r, 404, map[string]any{"error": "Not found."}, nil, nil)
	}
	empty := func(status int, location string) {
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.Header().Set("Content-Length", "0")
		setSecurityHeaders(w, r)
		w.WriteHeader(status)
	}

	rel := strings.TrimPrefix(r.URL.Path, "/")
	if rel == "" {
		rel = "index.html"
	}
	if rel == "admin" {
		empty(301, "/admin/")
		return
	}
	if strings.HasSuffix(rel, "/") {
		rel += "index.html"
	}
	if rel == "favicon.ico" {
		empty(204, "")
		return
	}

	// Seguridad: dili pwede ang tinago nga file (nagsugod sa "."), "..", o folder sa gawas sa lista
	parts := strings.Split(rel, "/")
	bad := !staticTop[parts[0]] || strings.Contains(rel, "\\") || strings.Contains(rel, "\x00")
	for _, p := range parts {
		if p == "" || strings.HasPrefix(p, ".") {
			bad = true
		}
	}
	if bad || (parts[0] == "admin" && rel != "admin/index.html") {
		notFound()
		return
	}

	full, err := filepath.EvalSymlinks(filepath.Join(rootDir, filepath.FromSlash(rel)))
	if err != nil || !strings.HasPrefix(full, rootDir+string(os.PathSeparator)) {
		notFound()
		return
	}
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() {
		notFound()
		return
	}
	data, err := os.ReadFile(full)
	if err != nil {
		notFound()
		return
	}

	ext := strings.ToLower(filepath.Ext(full))
	ctype := mimeTypes[ext]
	if ctype == "" {
		ctype = mime.TypeByExtension(ext)
	}
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Cache-Control", "no-cache")
	setSecurityHeaders(w, r)
	w.WriteHeader(200)
	if r.Method != http.MethodHead {
		w.Write(data)
	}
}

// ---------------------------------------------------------------------------
// Logging — isulat sa terminal/Render logs ang matag request (walay query string, aron walay sekreto)
// ---------------------------------------------------------------------------

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if os.Getenv("CARE_QUIET") != "1" {
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
		}
	})
}
