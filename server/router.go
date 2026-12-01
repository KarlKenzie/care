// router.go — ang listahan sa tanang API address (routes), ang pag-check kung kinsa ang naka-sign in,
// ug ang proteksyon sa doble nga click (idempotency).
package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// ===========================================================================
// CTX — ang "konteksto" sa usa ka request: unsa ang gipadala sa browser ug kinsa ang user.
// ===========================================================================

// Ctx — gi-pass sa matag API function.
type Ctx struct {
	W       http.ResponseWriter
	R       *http.Request
	Body    map[string]any // ang JSON nga gipadala sa browser (bakante kung wala)
	RawBody any            // parehas nga body sa orihinal nga porma (gamit sa idempotency)
	Account *Account       // ang naka-sign in nga user (nil kung public ang route)
	IdemKey string         // ang "Idempotency-Key" header (unique nga key matag click)
	Replay  bool           // true kung gibalik ang daan nga resulta tungod sa doble nga click
	cookies []string       // mga Set-Cookie nga ipadala balik
}

// ip — ang IP address sa user. Kung naa sa luyo sa Render (trust_proxy), basahon ang X-Forwarded-For.
func (c *Ctx) ip() string {
	if cfg.TrustProxy {
		if xf := c.R.Header.Get("X-Forwarded-For"); xf != "" {
			return truncate(strings.TrimSpace(strings.Split(xf, ",")[0]), 64)
		}
	}
	host, _, err := net.SplitHostPort(c.R.RemoteAddr)
	if err != nil {
		return c.R.RemoteAddr
	}
	return host
}

// isHTTPS — nag-agi ba ang request sa HTTPS? (aron Secure ang cookie)
func (c *Ctx) isHTTPS() bool {
	if b, ok := cfg.CookieSecure.(bool); ok {
		return b
	}
	return cfg.TrustProxy && c.R.Header.Get("X-Forwarded-Proto") == "https"
}

// cookie — basahon ang value sa cookie (bakante kung wala).
func (c *Ctx) cookie(name string) string {
	ck, err := c.R.Cookie(name)
	if err != nil {
		return ""
	}
	return ck.Value
}

// putCookie — ibutang (o papason, kung clear=true) ang session cookie. HttpOnly = dili mabasa sa JavaScript.
func (c *Ctx) putCookie(kind, token string, clear bool) {
	value := token
	if clear {
		value = ""
	}
	parts := []string{"care_" + kind + "=" + value, "Path=/", "HttpOnly", "SameSite=Lax"}
	if clear {
		parts = append(parts, "Max-Age=0")
	}
	if c.isHTTPS() {
		parts = append(parts, "Secure")
	}
	c.cookies = append(c.cookies, strings.Join(parts, "; "))
}

// ===========================================================================
// SESSIONS — kinsa ang naka-sign in (gibase sa cookie)
// ===========================================================================

var accountColsA = prefixCols("a.", accountCols)

// sessionAccount — ang account nga naka-sign in (kind = "admin" o "portal"), o nil kung wala/expire na.
func sessionAccount(ctx *Ctx, kind string) (*Account, error) {
	tok := ctx.cookie("care_" + kind)
	if tok == "" {
		return nil, nil
	}
	hash := sha(tok)

	var a Account
	var created, seen int64
	row := db.QueryRow("SELECT "+accountColsA+", s.created, s.last_seen FROM sessions s JOIN accounts a ON a.n=s.account_n"+
		" WHERE s.token_hash=$1 AND s.kind=$2 AND a.pending=0", hash, kind)
	if err := row.Scan(append(accountDest(&a), &created, &seen)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	now := time.Now().Unix()
	if now-created > sessionMaxS || now-seen > sessionIdleS || a.Status != "Active" {
		if _, err := db.Exec("DELETE FROM sessions WHERE token_hash=$1", hash); err != nil {
			return nil, err
		}
		return nil, nil
	}
	if (kind == "admin") != (a.Role == "ADMIN") { // ang admin cookie para sa admin ra
		return nil, nil
	}
	if now-seen > 60 {
		if _, err := db.Exec("UPDATE sessions SET last_seen=$1 WHERE token_hash=$2", now, hash); err != nil {
			return nil, err
		}
	}
	return &a, nil
}

// newSession — himoa og bag-ong session ug ipadala ang cookie. Ang daan nga session sa parehas nga browser tangtangon.
func newSession(ctx *Ctx, q Querier, acc *Account, kind string) error {
	if old := ctx.cookie("care_" + kind); old != "" {
		if _, err := q.Exec("DELETE FROM sessions WHERE token_hash=$1", sha(old)); err != nil {
			return err
		}
	}
	tok := newToken()
	now := time.Now().Unix()
	if _, err := q.Exec("INSERT INTO sessions(token_hash,account_n,kind,created,last_seen) VALUES($1,$2,$3,$4,$5)",
		sha(tok), acc.N, kind, now, now); err != nil {
		return err
	}
	if _, err := q.Exec("DELETE FROM sessions WHERE created < $1", now-sessionMaxS); err != nil {
		return err
	}
	ctx.putCookie(kind, tok, false)
	return nil
}

// ===========================================================================
// ROUTES — unsa nga function ang motubag sa matag address
// ===========================================================================

// Params — ang mga bahin sa address, pananglitan {"uid": "U-005"}
type Params map[string]string

// HandlerFunc — ang porma sa matag API function: mo-return og (status, data, error).
type HandlerFunc func(ctx *Ctx, p Params) (int, any, error)

// Auth — kinsa ang pwede mo-gamit sa route.
//   Kind "":       public (bisan kinsa)
//   Kind "admin":  administrator ra
//   Kind "portal": SQRT/Clinic (ang Roles ang pwede)
//   Kind "any":    bisan kinsa nga naka-sign in (admin o portal)
type Auth struct {
	Kind  string
	Roles []string
}

var (
	authPublic     = Auth{}
	authAdmin      = Auth{Kind: "admin"}
	authAny        = Auth{Kind: "any"}
	authSQRTClinic = Auth{Kind: "portal", Roles: []string{"SQRT", "CLINIC"}}
	authClinic     = Auth{Kind: "portal", Roles: []string{"CLINIC"}}
	authSQRT       = Auth{Kind: "portal", Roles: []string{"SQRT"}}
)

// Route — usa ka linya sa listahan.
type Route struct {
	Method  string
	Pattern *regexp.Regexp
	Handler HandlerFunc
	Auth    Auth
	Idem    bool // true = protektado batok sa doble nga click (Idempotency-Key)
}

func route(method, pattern string, h HandlerFunc, auth Auth, idem bool) Route {
	return Route{Method: method, Pattern: regexp.MustCompile("^" + pattern), Handler: h, Auth: auth, Idem: idem}
}

// routes — ang tanang API address. (Ang `(?P<uid>[^/]+)` mokuha sa bahin sa address ug ihatag isip Params["uid"].)
var routes = []Route{
	route("GET", `/api/health$`, apiHealth, authPublic, false),
	route("GET", `/api/session$`, apiSession, authPublic, false),
	route("POST", `/api/login$`, apiLogin, authPublic, false),
	route("POST", `/api/logout$`, apiLogout, authPublic, false),
	route("POST", `/api/reset-request$`, apiResetRequest, authPublic, true),
	route("GET", `/api/config$`, apiConfig, authAdmin, false),
	route("GET", `/api/data$`, apiData, authAny, false),
	route("POST", `/api/password$`, apiChangePassword, authAny, true),
	route("POST", `/api/audit$`, apiAudit, authSQRTClinic, false),

	// admin: accounts
	route("POST", `/api/admin/accounts$`, apiCreateAccount, authAdmin, true),
	route("PATCH", `/api/admin/accounts/(?P<uid>[^/]+)$`, apiUpdateAccount, authAdmin, true),
	route("POST", `/api/admin/accounts/(?P<uid>[^/]+)/status$`, apiSetStatus, authAdmin, true),
	route("DELETE", `/api/admin/accounts/(?P<uid>[^/]+)$`, apiDeleteAccount, authAdmin, true),

	// admin: password requests
	route("POST", `/api/admin/requests/(?P<id>[^/]+)/reset$`, apiRequestReset, authAdmin, true),
	route("POST", `/api/admin/requests/(?P<id>[^/]+)/dismiss$`, apiRequestDismiss, authAdmin, true),

	// clinic: students
	route("POST", `/api/students$`, apiCreateStudent, authClinic, true),
	route("PATCH", `/api/students/(?P<sid>[^/]+)$`, apiUpdateStudent, authClinic, true),

	// SQRT + clinic: reports
	route("POST", `/api/reports$`, apiCreateReport, authSQRT, true),
	route("POST", `/api/reports/(?P<id>[^/]+)/assessment$`, apiAssessReport, authClinic, true),
	route("POST", `/api/reports/(?P<id>[^/]+)/resolve$`, apiResolveReport, authClinic, true),
}

// authenticate — susihon kung husto ang naka-sign in nga user para sa route. Kung oo, ibutang sa ctx.Account.
func authenticate(ctx *Ctx, a Auth) error {
	if a.Kind == "" {
		return nil
	}
	kind := a.Kind
	if a.Kind == "any" { // "any" = bisan unsa nga session ang giingon sa caller nga gigamit niya
		kind = ctx.R.URL.Query().Get("kind")
		if kind == "" {
			kind = asString(ctx.Body["kind"])
		}
		if kind != "admin" && kind != "portal" {
			return apiErr(400, "Invalid request.")
		}
	}

	acc, err := sessionAccount(ctx, kind)
	if err != nil {
		return err
	}
	if acc == nil {
		return &ApiError{Status: 401, Message: "Your session has ended. Please sign in again.",
			Extra: map[string]any{"signedOut": true}}
	}
	if a.Kind == "portal" && len(a.Roles) > 0 && !contains(a.Roles, acc.Role) {
		return apiErr(403, "Your role is not allowed to do that.")
	}
	ctx.Account = acc
	return nil
}

// dispatch — pangitaa ang husto nga route, i-check ang user, ug ipadagan ang function.
func dispatch(ctx *Ctx, method, path string) (int, any, error) {
	foundPath := false
	for _, rt := range routes {
		m := rt.Pattern.FindStringSubmatch(path)
		if m == nil {
			continue
		}
		foundPath = true
		if rt.Method != method {
			continue
		}
		if err := authenticate(ctx, rt.Auth); err != nil {
			return 0, nil, err
		}
		params := Params{}
		for i, name := range rt.Pattern.SubexpNames() {
			if i > 0 && name != "" {
				params[name] = m[i]
			}
		}
		if !rt.Idem || ctx.IdemKey == "" {
			return rt.Handler(ctx, params)
		}
		return runIdempotent(ctx, rt, method, path, params)
	}
	if foundPath {
		return 0, nil, apiErr(405, "Method not allowed.")
	}
	return 0, nil, apiErr(404, "Not found.")
}

// runIdempotent — kung parehas nga Idempotency-Key + parehas nga data ang madawat pag-usab (doble nga click,
// o duha ka tab), ibalik ang UNANG resulta imbes himoon pag-usab.
func runIdempotent(ctx *Ctx, rt Route, method, path string, params Params) (int, any, error) {
	scope := "ip:" + ctx.ip()
	if ctx.Account != nil {
		scope = fmt.Sprintf("u%d", ctx.Account.N)
	}
	rawJSON, _ := json.Marshal(ctx.RawBody)
	bodyHash := sha(string(rawJSON))
	endpoint := method + " " + path

	// ang sabay nga duplicate maghulat dinhi, dayon makakuha sa unang tubag
	unlock := locks.Lock(scope + endpoint + ctx.IdemKey)
	defer unlock()

	var storedHash, storedResp string
	var storedStatus int
	err := db.QueryRow("SELECT body_hash, status, response FROM idempotency WHERE scope=$1 AND key=$2 AND endpoint=$3",
		scope, ctx.IdemKey, endpoint).Scan(&storedHash, &storedStatus, &storedResp)
	if err == nil && storedHash == bodyHash {
		ctx.Replay = true
		return storedStatus, json.RawMessage(storedResp), nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, err
	}

	status, payload, herr := rt.Handler(ctx, params)
	if herr != nil {
		return 0, nil, herr
	}
	if status >= 200 && status < 300 {
		respJSON, merr := json.Marshal(payload)
		if merr != nil {
			return 0, nil, merr
		}
		_, err = db.Exec("INSERT INTO idempotency(scope,key,endpoint,body_hash,status,response,created) VALUES($1,$2,$3,$4,$5,$6,$7)"+
			" ON CONFLICT (scope,key,endpoint) DO UPDATE SET body_hash=EXCLUDED.body_hash,"+
			" status=EXCLUDED.status, response=EXCLUDED.response, created=EXCLUDED.created",
			scope, ctx.IdemKey, endpoint, bodyHash, status, string(respJSON), nowMs())
		if err != nil {
			return 0, nil, err
		}
	}
	return status, payload, nil
}
