// api_admin.go — ang buhat sa administrator: paghimo/pag-edit/pag-delete og account, ug pag-handle sa password requests.
package main

import (
	"database/sql"
	"fmt"
	"strings"
)

// AccountForm — ang gi-limpyo nga datos gikan sa account form.
type AccountForm struct {
	First, Last, User, Role, Dept, Status, Email string
}

// readAccountForm — basahon ug susihon ang account form gikan sa browser.
func readAccountForm(b map[string]any) (*AccountForm, error) {
	f := &AccountForm{
		First:  collapseSpaces(clean(b["first"], 80)),
		Last:   collapseSpaces(clean(b["last"], 80)),
		User:   clean(b["user"], 60),
		Role:   asString(b["role"]),
		Dept:   asString(b["dept"]),
		Status: asString(b["status"]),
		Email:  strings.ToLower(clean(b["email"], 120)),
	}

	var missing []string
	if f.First == "" {
		missing = append(missing, "First name")
	}
	if f.Last == "" {
		missing = append(missing, "Last name")
	}
	if f.User == "" {
		missing = append(missing, "Username")
	}
	if f.Email == "" {
		missing = append(missing, "Gmail")
	}
	if len(missing) > 0 {
		return nil, apiErr(400, "Missing: "+strings.Join(missing, ", "))
	}

	if pr := nameProblem(f.First, "First name"); pr != "" {
		return nil, apiErr(400, pr)
	}
	if pr := nameProblem(f.Last, "Last name"); pr != "" {
		return nil, apiErr(400, pr)
	}
	if pr := usernameProblem(f.User); pr != "" {
		return nil, apiErr(400, pr)
	}
	if !contains(roles, f.Role) {
		return nil, apiErr(400, "Choose a role.")
	}
	if !contains(depts, f.Dept) {
		return nil, apiErr(400, "Choose a department.")
	}
	if f.Status != "Active" && f.Status != "Inactive" {
		return nil, apiErr(400, "Choose a status.")
	}
	return f, nil
}

// apiCreateAccount — maghimo og bag-ong account. Ang ID (pananglitan CLN-004) awtomatiko.
// Ang sunod nga lakang: ang account gi-save una nga "pending", dayon ipadala ang email, ug kung malampuson
// ra, himoong tinuod (pending=0). Kung napakyas ang email, papason ang account.
func apiCreateAccount(ctx *Ctx, p Params) (int, any, error) {
	b := ctx.Body
	me := ctx.Account

	f, err := readAccountForm(b)
	if err != nil {
		return 0, nil, err
	}
	pw := b["password"]
	pr := gmailProblem(f.Email)
	if pr == "" {
		pr = passwordProblem(pw)
	}
	if pr != "" {
		return 0, nil, apiErr(400, pr)
	}
	password := asString(pw)
	ek := emailKey(f.Email)
	name := f.First + " " + f.Last
	pwHash := hashPassword(password) // gihimo una sa gawas sa transaction aron dili molugway ang lock
	made := strings.SplitN(stamp(), ",", 2)[0]

	var n int
	var idno string
	err = withTx(func(tx *sql.Tx) error {
		taken, err := rowExists(tx, "SELECT 1 FROM accounts WHERE username_key=$1", strings.ToLower(f.User))
		if err != nil {
			return err
		}
		if taken {
			return apiErr(409, "That username already exists.")
		}
		used, err := rowExists(tx, "SELECT 1 FROM accounts WHERE email_key=$1", ek)
		if err != nil {
			return err
		}
		if used {
			return apiErr(409, "That Gmail is already used by another account.")
		}

		// Ang sunod nga numero sa ID para sa maong role (CLN-001, CLN-002 ...)
		var lastNo sql.NullInt64
		err = tx.QueryRow("SELECT MAX(CASE WHEN split_part(idno,'-',2) ~ '^[0-9]+$' THEN CAST(split_part(idno,'-',2) AS INTEGER) END)"+
			" FROM accounts WHERE role=$1", f.Role).Scan(&lastNo)
		if err != nil {
			return err
		}
		idno = fmt.Sprintf("%s-%03d", idPrefix[f.Role], lastNo.Int64+1) // kung NULL, 0+1

		err = tx.QueryRow(
			"INSERT INTO accounts(first,last,name,username,username_key,role,idno,dept,email,email_key,status,last_in,made,pw_hash,pending)"+
				" VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'Never',$12,$13,1) RETURNING n",
			f.First, f.Last, name, f.User, strings.ToLower(f.User), f.Role, idno, f.Dept, f.Email, ek, f.Status, made, pwHash).Scan(&n)
		if err != nil {
			if isIntegrityError(err) {
				return apiErr(409, "That username or Gmail is already used by another account.")
			}
			return err
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}

	// Ipadala ang email BAG-O pa makita ang account; ang pending nga laray nag-reserve na sa username ug Gmail.
	res := sendCredentials(f.Email, name, f.User, password, "new")
	if !res.OK {
		if _, derr := db.Exec("DELETE FROM accounts WHERE n=$1", n); derr != nil {
			return 0, nil, derr
		}
		return 0, nil, errorf(502, "Gmail does not exist or cannot receive email. The account was not created. (%s)", res.Error)
	}

	err = withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE accounts SET pending=0 WHERE n=$1", n); err != nil {
			return err
		}
		return addLog(tx, me.Name, "ADMIN", "Created user account", name+" — "+idno, true)
	})
	if err != nil {
		return 0, nil, err
	}

	acc, err := findAccount(db, "n=$1", n)
	if err != nil {
		return 0, nil, err
	}
	return 201, map[string]any{"account": pubAccount(acc), "sent": res.Sent}, nil
}

// apiUpdateAccount — usbon ang account (ngalan, username, role, Gmail, status, ug optional nga bag-ong password).
func apiUpdateAccount(ctx *Ctx, p Params) (int, any, error) {
	n, err := idToN(p["uid"], "U-")
	if err != nil {
		return 0, nil, err
	}
	b := ctx.Body
	me := ctx.Account

	unlock := locks.Lock(fmt.Sprintf("acct:%d", n)) // dili mag-sabay ang duha ka edit sa parehas nga account
	defer unlock()

	u, err := findAccount(db, "n=$1 AND pending=0", n)
	if err != nil {
		return 0, nil, err
	}
	if u == nil {
		return 0, nil, apiErr(404, "Account not found.")
	}
	f, err := readAccountForm(b)
	if err != nil {
		return 0, nil, err
	}
	if u.N == me.N && (f.Status != "Active" || f.Role != "ADMIN") {
		return 0, nil, apiErr(400, "You cannot deactivate or change the role of your own account.")
	}
	taken, err := rowExists(db, "SELECT 1 FROM accounts WHERE username_key=$1 AND n<>$2", strings.ToLower(f.User), n)
	if err != nil {
		return 0, nil, err
	}
	if taken {
		return 0, nil, apiErr(400, "That username is taken.")
	}

	ek := u.EmailKey
	if f.Email != strings.ToLower(u.Email) { // nausab ang Gmail
		if pr := gmailProblem(f.Email); pr != "" {
			return 0, nil, apiErr(400, pr)
		}
		ek = emailKey(f.Email)
		used, err := rowExists(db, "SELECT 1 FROM accounts WHERE email_key=$1 AND n<>$2", ek, n)
		if err != nil {
			return 0, nil, err
		}
		if used {
			return 0, nil, apiErr(409, "That Gmail is already used by another account.")
		}
	}

	name := f.First + " " + f.Last
	rawPw := b["password"]
	pwProvided := rawPw != nil && rawPw != ""
	newPw := ""
	newHash := ""
	var res MailResult
	if pwProvided {
		if pr := passwordProblem(rawPw); pr != "" {
			return 0, nil, apiErr(400, pr)
		}
		newPw = asString(rawPw)
		res = sendCredentials(f.Email, name, f.User, newPw, "reset")
		if !res.OK {
			return 0, nil, errorf(502, "Gmail does not exist or cannot receive email. Nothing was changed. (%s)", res.Error)
		}
		newHash = hashPassword(newPw)
	}

	was := u.Role
	err = withTx(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE accounts SET first=$1, last=$2, name=$3, username=$4, username_key=$5, role=$6, dept=$7, status=$8, email=$9, email_key=$10 WHERE n=$11",
			f.First, f.Last, name, f.User, strings.ToLower(f.User), f.Role, f.Dept, f.Status, f.Email, ek, n)
		if err != nil {
			return err
		}
		if pwProvided {
			if _, err = tx.Exec("UPDATE accounts SET pw_hash=$1 WHERE n=$2", newHash, n); err != nil {
				return err
			}
		}
		// kung nausab ang password, status o role: i-sign out ang user sa tanang device
		if pwProvided || f.Status != "Active" || f.Role != was {
			if _, err = tx.Exec("DELETE FROM sessions WHERE account_n=$1", n); err != nil {
				return err
			}
		}
		action := "Updated user account"
		if pwProvided {
			action = "Reset password"
		} else if was != f.Role {
			action = "Changed user role"
		}
		return addLog(tx, me.Name, "ADMIN", action, name+" — "+u.IDNo.String, true)
	})
	if err != nil {
		if isIntegrityError(err) {
			return 0, nil, apiErr(409, "That username or Gmail is already used by another account.")
		}
		return 0, nil, err
	}

	acc, err := findAccount(db, "n=$1", n)
	if err != nil {
		return 0, nil, err
	}
	return 200, map[string]any{"account": pubAccount(acc), "was": was, "sent": pwProvided && res.Sent, "reset": pwProvided}, nil
}

// apiSetStatus — i-Active o i-Inactive ang account.
func apiSetStatus(ctx *Ctx, p Params) (int, any, error) {
	n, err := idToN(p["uid"], "U-")
	if err != nil {
		return 0, nil, err
	}
	status := asString(ctx.Body["status"])
	me := ctx.Account
	if status != "Active" && status != "Inactive" {
		return 0, nil, apiErr(400, "Invalid request.")
	}
	if n == me.N {
		return 0, nil, apiErr(400, "You cannot deactivate your own account.")
	}

	err = withTx(func(tx *sql.Tx) error {
		u, err := findAccount(tx, "n=$1 AND pending=0", n)
		if err != nil {
			return err
		}
		if u == nil {
			return apiErr(404, "Account not found.")
		}
		if u.Status == status { // balik-balik nga click: walay usbon, walay log
			return nil
		}
		if _, err = tx.Exec("UPDATE accounts SET status=$1 WHERE n=$2", status, n); err != nil {
			return err
		}
		action := "Reactivated user account"
		if status == "Inactive" {
			if _, err = tx.Exec("DELETE FROM sessions WHERE account_n=$1", n); err != nil {
				return err
			}
			action = "Deactivated user account"
		}
		return addLog(tx, me.Name, "ADMIN", action, "—", true)
	})
	if err != nil {
		return 0, nil, err
	}

	acc, err := findAccount(db, "n=$1", n)
	if err != nil {
		return 0, nil, err
	}
	if acc == nil {
		return 0, nil, apiErr(404, "Account not found.")
	}
	return 200, map[string]any{"account": pubAccount(acc)}, nil
}

// apiDeleteAccount — papason ang account. Ang iyang sessions ug password requests mawala usab; ang logs magpabilin.
func apiDeleteAccount(ctx *Ctx, p Params) (int, any, error) {
	n, err := idToN(p["uid"], "U-")
	if err != nil {
		return 0, nil, err
	}
	me := ctx.Account
	if n == me.N {
		return 0, nil, apiErr(400, "You cannot delete your own account.")
	}

	err = withTx(func(tx *sql.Tx) error {
		u, err := findAccount(tx, "n=$1 AND pending=0", n)
		if err != nil {
			return err
		}
		if u == nil {
			return apiErr(404, "Account not found.")
		}
		if _, err = tx.Exec("DELETE FROM accounts WHERE n=$1", n); err != nil {
			return err
		}
		who := u.IDNo.String
		if who == "" {
			who = fmt.Sprintf("U-%03d", n)
		}
		return addLog(tx, me.Name, "ADMIN", "Deleted user account", u.Name+" — "+who, true)
	})
	if err != nil {
		return 0, nil, err
	}
	return 200, map[string]any{"ok": true}, nil
}

// apiRequestReset — ang admin mohatag og bag-ong username/password para sa usa ka "forgot password" request.
func apiRequestReset(ctx *Ctx, p Params) (int, any, error) {
	rn, err := idToN(p["id"], "PR-")
	if err != nil {
		return 0, nil, err
	}
	b := ctx.Body
	me := ctx.Account
	user := clean(b["user"], 60)
	if user == "" {
		return 0, nil, apiErr(400, "Enter a username.")
	}
	pr := usernameProblem(user)
	if pr == "" {
		pr = passwordProblem(b["password"])
	}
	if pr != "" {
		return 0, nil, apiErr(400, pr)
	}
	pw := asString(b["password"])

	unlock := locks.Lock(fmt.Sprintf("reqhandle:%d", rn)) // duha ka click/tab dili makapadala og duha ka email
	defer unlock()

	r, err := findRequest(db, "n=$1", rn)
	if err != nil {
		return 0, nil, err
	}
	if r == nil {
		return 0, nil, apiErr(404, "Request not found.")
	}
	if r.Status != "Pending" {
		return 0, nil, apiErr(409, "This request was already handled.")
	}
	a, err := findAccount(db, "n=$1", r.AccountN)
	if err != nil {
		return 0, nil, err
	}
	if a == nil {
		return 0, nil, apiErr(404, "Account not found.")
	}
	taken, err := rowExists(db, "SELECT 1 FROM accounts WHERE username_key=$1 AND n<>$2", strings.ToLower(user), a.N)
	if err != nil {
		return 0, nil, err
	}
	if taken {
		return 0, nil, apiErr(400, "That username is taken.")
	}

	res := sendCredentials(a.Email, a.Name, user, pw, "reset")
	if !res.OK {
		return 0, nil, errorf(502, "Gmail does not exist or cannot receive email. Nothing was changed. (%s)", res.Error)
	}

	newHash := hashPassword(pw)
	err = withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE accounts SET username=$1, username_key=$2, pw_hash=$3 WHERE n=$4",
			user, strings.ToLower(user), newHash, a.N); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM sessions WHERE account_n=$1", a.N); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE requests SET status='Done', handled=$1 WHERE n=$2", stamp(), rn); err != nil {
			return err
		}
		return addLog(tx, me.Name, "ADMIN", "Reset password (request)", a.Name+" — "+a.IDNo.String, true)
	})
	if err != nil {
		return 0, nil, err
	}
	return 200, map[string]any{"sent": res.Sent, "email": a.Email, "first": a.First}, nil
}

// apiRequestDismiss — i-dismiss ang request (dili na i-reset ang password).
func apiRequestDismiss(ctx *Ctx, p Params) (int, any, error) {
	rn, err := idToN(p["id"], "PR-")
	if err != nil {
		return 0, nil, err
	}
	me := ctx.Account

	err = withTx(func(tx *sql.Tx) error {
		r, err := findRequest(tx, "n=$1", rn)
		if err != nil {
			return err
		}
		if r == nil {
			return apiErr(404, "Request not found.")
		}
		if r.Status != "Pending" { // balik-balik nga click: walay usbon
			return nil
		}
		if _, err = tx.Exec("UPDATE requests SET status='Dismissed', handled=$1 WHERE n=$2", stamp(), rn); err != nil {
			return err
		}
		return addLog(tx, me.Name, "ADMIN", "Dismissed password request", r.IDNo, true)
	})
	if err != nil {
		return 0, nil, err
	}
	return 200, map[string]any{"ok": true}, nil
}
