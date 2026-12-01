// api_auth.go — sign in, sign out, pagkuha sa data, pag-usab og password, ug "forgot password" request.
package main

import (
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf8"
)

// apiHealth — gamit sa Render aron masayran kung buhi ang server.
func apiHealth(ctx *Ctx, p Params) (int, any, error) {
	return 200, map[string]any{"ok": true}, nil
}

// apiSession — kinsa ang naka-sign in karon? (gitawag sa browser sa pag-open sa page)
func apiSession(ctx *Ctx, p Params) (int, any, error) {
	kind := ctx.R.URL.Query().Get("kind")
	if kind != "admin" && kind != "portal" {
		return 0, nil, apiErr(400, "Invalid request.")
	}
	acc, err := sessionAccount(ctx, kind)
	if err != nil {
		return 0, nil, err
	}
	if acc == nil {
		return 200, map[string]any{"account": nil}, nil
	}
	return 200, map[string]any{"account": pubAccount(acc)}, nil
}

// apiLogin — sign in. Pagkahuman sa 6 ka sayop sulod sa 10 minutos, mohulat una.
func apiLogin(ctx *Ctx, p Params) (int, any, error) {
	b := ctx.Body
	username := clean(b["username"], 80)
	password := asString(b["password"])
	role := asString(b["role"])

	if !contains(roles, role) {
		return 0, nil, apiErr(400, "Invalid request.")
	}
	if username == "" {
		return 0, nil, apiErr(400, "Enter your username.")
	}
	if password == "" {
		return 0, nil, apiErr(400, "Enter your password.")
	}
	if utf8.RuneCountInString(password) > 200 {
		return 0, nil, apiErr(400, "That username or password is not correct.")
	}

	// Limitasyon sa pagsulay: matag user+IP, ug matag IP
	ip := ctx.ip()
	k1 := "login:" + ip + ":" + strings.ToLower(username)
	k2 := "loginip:" + ip
	c1, err := throttleCount(db, k1, 600)
	if err != nil {
		return 0, nil, err
	}
	c2, err := throttleCount(db, k2, 600)
	if err != nil {
		return 0, nil, err
	}
	if c1 >= 6 || c2 >= 40 {
		return 0, nil, apiErr(429, "Too many sign-in attempts. Please wait 10 minutes and try again.")
	}

	acc, err := findAccount(db, "username_key=$1 AND pending=0", strings.ToLower(username))
	if err != nil {
		return 0, nil, err
	}
	good := acc != nil && acc.Role == role && verifyPassword(password, acc.PwHash)
	if acc == nil {
		verifyPassword(password, dummyHash) // parehas ang kadugayon bisan wala ang user
	}
	if !good {
		if err = throttleHit(db, k1); err != nil {
			return 0, nil, err
		}
		if err = throttleHit(db, k2); err != nil {
			return 0, nil, err
		}
		who := username
		if acc != nil {
			who = acc.Name
		}
		if err = addLog(db, who, role, "Sign-in attempt", "—", false); err != nil {
			return 0, nil, err
		}
		return 0, nil, apiErr(401, "That username or password is not correct.")
	}
	if acc.Status != "Active" {
		if err = addLog(db, acc.Name, acc.Role, "Sign-in attempt", "—", false); err != nil {
			return 0, nil, err
		}
		return 0, nil, apiErr(403, "This account is inactive. Contact the administrator.")
	}

	kind := "portal"
	if role == "ADMIN" {
		kind = "admin"
	}
	newHash := ""
	if needsRehash(acc.PwHash) {
		newHash = hashPassword(password)
	}
	err = withTx(func(tx *sql.Tx) error {
		if newHash != "" {
			if _, err := tx.Exec("UPDATE accounts SET pw_hash=$1 WHERE n=$2", newHash, acc.N); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE accounts SET last_in=$1 WHERE n=$2", stamp(), acc.N); err != nil {
			return err
		}
		if err := addLog(tx, acc.Name, acc.Role, "Signed in", "—", true); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM throttle WHERE k=$1", k1); err != nil {
			return err
		}
		return newSession(ctx, tx, acc, kind)
	})
	if err != nil {
		return 0, nil, err
	}

	fresh, err := findAccount(db, "n=$1", acc.N)
	if err != nil {
		return 0, nil, err
	}
	return 200, map[string]any{"account": pubAccount(fresh)}, nil
}

// apiLogout — sign out: papason ang session sa database ug sa cookie.
func apiLogout(ctx *Ctx, p Params) (int, any, error) {
	kind := asString(ctx.Body["kind"])
	if kind != "admin" && kind != "portal" {
		return 0, nil, apiErr(400, "Invalid request.")
	}
	if tok := ctx.cookie("care_" + kind); tok != "" {
		if _, err := db.Exec("DELETE FROM sessions WHERE token_hash=$1", sha(tok)); err != nil {
			return 0, nil, err
		}
	}
	ctx.putCookie(kind, "", true)
	return 200, map[string]any{"ok": true}, nil
}

// apiConfig — naka-set up ba ang email? (admin ra)
func apiConfig(ctx *Ctx, p Params) (int, any, error) {
	return 200, map[string]any{"email": emailConfigured()}, nil
}

// apiData — ang tanang data nga kinahanglan sa screen. Ang admin makakita og accounts/logs/requests;
// ang SQRT ug clinic makakita og students/reports.
func apiData(ctx *Ctx, p Params) (int, any, error) {
	me := ctx.Account

	if me.Role == "ADMIN" {
		accounts, err := listAccounts(db, "pending=0")
		if err != nil {
			return 0, nil, err
		}
		accountsOut := make([]map[string]any, 0, len(accounts))
		for _, a := range accounts {
			accountsOut = append(accountsOut, pubAccount(a))
		}

		logs, err := listLogs(db, 1000)
		if err != nil {
			return 0, nil, err
		}
		totalLogs, err := countRows(db, "SELECT COUNT(*) FROM logs")
		if err != nil {
			return 0, nil, err
		}
		fails, err := countRows(db, "SELECT COUNT(*) FROM logs WHERE ok=0")
		if err != nil {
			return 0, nil, err
		}

		requests, err := listRequests(db)
		if err != nil {
			return 0, nil, err
		}
		requestsOut := make([]map[string]any, 0, len(requests))
		for _, r := range requests {
			requestsOut = append(requestsOut, pubRequest(r))
		}

		return 200, map[string]any{
			"accounts": accountsOut, "logs": logs, "requests": requestsOut,
			"students": []any{}, "reports": []any{},
			"stats": map[string]any{"logs": totalLogs, "fails": fails},
		}, nil
	}

	students, err := listStudents(db)
	if err != nil {
		return 0, nil, err
	}
	studentsOut := make([]map[string]any, 0, len(students))
	for _, s := range students {
		studentsOut = append(studentsOut, pubStudent(s))
	}
	reports, err := listReports(db)
	if err != nil {
		return 0, nil, err
	}
	reportsOut := make([]map[string]any, 0, len(reports))
	for _, r := range reports {
		reportsOut = append(reportsOut, pubReport(r))
	}
	return 200, map[string]any{
		"accounts": []map[string]any{pubAccount(me)}, "logs": []any{}, "requests": []any{},
		"students": studentsOut, "reports": reportsOut,
		"stats": map[string]any{"logs": 0, "fails": 0},
	}, nil
}

// apiChangePassword — ang user mag-usab sa iyang kaugalingong password.
func apiChangePassword(ctx *Ctx, p Params) (int, any, error) {
	b := ctx.Body
	me := ctx.Account
	current := asString(b["current"])
	if current == "" {
		return 0, nil, apiErr(400, "Enter your current password.")
	}
	if prob := passwordProblem(b["next"]); prob != "" {
		return 0, nil, apiErr(400, prob)
	}
	next := asString(b["next"])

	var stored string
	if err := db.QueryRow("SELECT pw_hash FROM accounts WHERE n=$1", me.N).Scan(&stored); err != nil {
		return 0, nil, err
	}
	if !verifyPassword(current, stored) {
		return 0, nil, apiErr(400, "Your current password is not correct.")
	}

	kind := "portal"
	if me.Role == "ADMIN" {
		kind = "admin"
	}
	newHash := hashPassword(next)
	keep := sha(ctx.cookie("care_" + kind))
	err := withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE accounts SET pw_hash=$1 WHERE n=$2", newHash, me.N); err != nil {
			return err
		}
		// i-sign out ang ubang device (ang karon nga browser magpabilin)
		if _, err := tx.Exec("DELETE FROM sessions WHERE account_n=$1 AND token_hash<>$2", me.N, keep); err != nil {
			return err
		}
		return addLog(tx, me.Name, me.Role, "Changed password", "—", true)
	})
	if err != nil {
		return 0, nil, err
	}
	return 200, map[string]any{"ok": true}, nil
}

// apiResetRequest — "forgot password" gikan sa sign-in page: naghimo og request para sa admin.
func apiResetRequest(ctx *Ctx, p Params) (int, any, error) {
	b := ctx.Body
	idno := strings.ToUpper(clean(b["idno"], 40))
	email := strings.ToLower(clean(b["email"], 120))
	if idno == "" || email == "" {
		return 0, nil, apiErr(400, "Enter your account ID and Gmail.")
	}

	k := "reset:" + ctx.ip()
	hits, err := throttleCount(db, k, 600)
	if err != nil {
		return 0, nil, err
	}
	if hits >= 8 {
		return 0, nil, apiErr(429, "Too many requests. Please wait a few minutes and try again.")
	}
	if err = throttleHit(db, k); err != nil {
		return 0, nil, err
	}

	acc, err := findAccount(db, "upper(idno)=$1 AND role<>'ADMIN' AND pending=0", idno)
	if err != nil {
		return 0, nil, err
	}
	if acc == nil || acc.EmailKey != emailKey(email) {
		return 0, nil, apiErr(404, "We could not match that account ID and Gmail.")
	}
	if acc.Status != "Active" {
		return 0, nil, apiErr(403, "This account is inactive. Contact the administrator.")
	}

	unlock := locks.Lock(fmt.Sprintf("reqcreate:%d", acc.N))
	defer unlock()
	err = withTx(func(tx *sql.Tx) error {
		pending, err := rowExists(tx, "SELECT 1 FROM requests WHERE account_n=$1 AND status='Pending'", acc.N)
		if err != nil {
			return err
		}
		if pending { // naa nay pending nga request; dili na maghimo og doble
			return nil
		}
		_, err = tx.Exec(`INSERT INTO requests(account_n,name,idno,role,email,"at",t,status) VALUES($1,$2,$3,$4,$5,$6,$7,'Pending')`,
			acc.N, acc.Name, acc.IDNo.String, acc.Role, acc.Email, stamp(), nowMs())
		if err != nil {
			return err
		}
		return addLog(tx, acc.Name, acc.Role, "Password reset request", acc.IDNo.String, true)
	})
	if err != nil {
		return 0, nil, err
	}
	return 200, map[string]any{"ok": true}, nil
}

// apiAudit — ang browser mo-log og "Searched students" / "Viewed record".
func apiAudit(ctx *Ctx, p Params) (int, any, error) {
	b := ctx.Body
	me := ctx.Account
	act := clean(b["act"], 60)
	rec := clean(b["rec"], 160)
	if rec == "" {
		rec = "—"
	}
	if !contains(loggableFromClient, act) {
		return 0, nil, apiErr(400, "Invalid request.")
	}
	// kontra sa spam: parehas nga tawo + parehas nga buhat + parehas nga record sulod sa 10 segundos = usa ra ka log
	dup, err := rowExists(db, "SELECT 1 FROM logs WHERE who=$1 AND act=$2 AND rec=$3 AND t>$4", me.Name, act, rec, nowMs()-10000)
	if err != nil {
		return 0, nil, err
	}
	if !dup {
		if err = addLog(db, me.Name, me.Role, act, rec, true); err != nil {
			return 0, nil, err
		}
	}
	return 200, map[string]any{"ok": true}, nil
}
