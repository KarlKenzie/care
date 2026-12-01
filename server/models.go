// models.go — ang porma sa data (Account, Student, Report, Request) ug kung giunsa kini basahon gikan sa database
// ug ipadala sa browser (ang mga pub... function).
package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// nullable — ang sql.NullString himoong text (kung naay sulod) o null (kung wala) para sa JSON.
func nullable(ns sql.NullString) any {
	if ns.Valid {
		return ns.String
	}
	return nil
}

// ===========================================================================
// ACCOUNT
// ===========================================================================

// Account — usa ka laray sa `accounts` table.
type Account struct {
	N           int
	First       string
	Last        string
	Name        string
	Username    string
	UsernameKey string
	Role        string
	IDNo        sql.NullString // mahimong walay sulod (NULL)
	Dept        string
	Email       string
	EmailKey    string
	Status      string
	LastIn      string
	Made        string
	PwHash      string
	Pending     int
}

// Ang mga column nga gikuha sa matag SELECT sa accounts (ang han-ay kinahanglan parehas sa accountDest).
const accountCols = "n, first, last, name, username, username_key, role, idno, dept, email, email_key, status, last_in, made, pw_hash, pending"

// prefixCols — butangan og alias ang matag column: "n, first" -> "a.n, a.first" (para sa JOIN).
func prefixCols(prefix, cols string) string {
	parts := strings.Split(cols, ", ")
	for i := range parts {
		parts[i] = prefix + parts[i]
	}
	return strings.Join(parts, ", ")
}

// accountDest — ang mga "adres" diin ibutang sa Scan ang matag column (parehas ang han-ay sa accountCols).
func accountDest(a *Account) []any {
	return []any{&a.N, &a.First, &a.Last, &a.Name, &a.Username, &a.UsernameKey, &a.Role, &a.IDNo, &a.Dept,
		&a.Email, &a.EmailKey, &a.Status, &a.LastIn, &a.Made, &a.PwHash, &a.Pending}
}

// findAccount — pangitaa ang USA ka account. Ibalik ang nil kung wala makit-i.
// Pananglitan: findAccount(db, "n=$1 AND pending=0", 5)
func findAccount(q Querier, where string, args ...any) (*Account, error) {
	row := q.QueryRow("SELECT "+accountCols+" FROM accounts WHERE "+where, args...)
	var a Account
	if err := row.Scan(accountDest(&a)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &a, nil
}

// listAccounts — tanang account nga motakdo, hurot sa `n`.
func listAccounts(q Querier, where string, args ...any) ([]*Account, error) {
	rows, err := q.Query("SELECT "+accountCols+" FROM accounts WHERE "+where+" ORDER BY n", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Account
	for rows.Next() {
		var a Account
		if err := rows.Scan(accountDest(&a)...); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

// pubAccount — ang account nga makita sa browser (WALAY password hash).
func pubAccount(a *Account) map[string]any {
	return map[string]any{
		"id": fmt.Sprintf("U-%03d", a.N), "name": a.Name, "first": a.First, "last": a.Last, "user": a.Username,
		"role": a.Role, "idno": nullable(a.IDNo), "dept": a.Dept, "email": a.Email, "status": a.Status,
		"last_in": a.LastIn, "made": a.Made,
	}
}

// ===========================================================================
// STUDENT
// ===========================================================================

// Student — usa ka laray sa `students` table (medical record).
type Student struct {
	ID         string
	First      string
	Last       string
	Prog       string
	Block      string
	Year       string
	Allergies  string
	Conditions string
	Treatments string
	Contact    string
	Updated    string
}

// ang `id::text` kay citext ang id sa database; gihimong text aron dali basahon.
const studentCols = "id::text, first, last, prog, block, year, allergies, conditions, treatments, contact, updated"

func studentDest(s *Student) []any {
	return []any{&s.ID, &s.First, &s.Last, &s.Prog, &s.Block, &s.Year, &s.Allergies, &s.Conditions, &s.Treatments, &s.Contact, &s.Updated}
}

func findStudent(q Querier, where string, args ...any) (*Student, error) {
	row := q.QueryRow("SELECT "+studentCols+" FROM students WHERE "+where, args...)
	var s Student
	if err := row.Scan(studentDest(&s)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &s, nil
}

func listStudents(q Querier) ([]*Student, error) {
	rows, err := q.Query("SELECT " + studentCols + " FROM students ORDER BY last, first")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Student
	for rows.Next() {
		var s Student
		if err := rows.Scan(studentDest(&s)...); err != nil {
			return nil, err
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

func pubStudent(s *Student) map[string]any {
	return map[string]any{
		"id": s.ID, "first": s.First, "last": s.Last, "prog": s.Prog, "block": s.Block, "year": s.Year,
		"allergies": s.Allergies, "conditions": s.Conditions, "treatments": s.Treatments,
		"contact": s.Contact, "updated": s.Updated,
	}
}

// ===========================================================================
// REPORT (rescue report)
// ===========================================================================

// Report — usa ka laray sa `reports` table.
type Report struct {
	N          int
	SID        string
	WhenTxt    string
	Place      string
	Reason     string
	Symptoms   string
	Actions    string
	Response   string
	Referred   string
	Notes      string
	T          int64
	ByTxt      string
	ByN        sql.NullInt64
	Status     string
	Assessment sql.NullString
	AssessedBy sql.NullString
	AssessedAt sql.NullString
}

const reportCols = "n, sid::text, when_txt, place, reason, symptoms, actions, response, referred, notes, t, by_txt, by_n, status, assessment, assessed_by, assessed_at"

func reportDest(r *Report) []any {
	return []any{&r.N, &r.SID, &r.WhenTxt, &r.Place, &r.Reason, &r.Symptoms, &r.Actions, &r.Response, &r.Referred,
		&r.Notes, &r.T, &r.ByTxt, &r.ByN, &r.Status, &r.Assessment, &r.AssessedBy, &r.AssessedAt}
}

// findReport — ang `tail` mao ang bahin human sa "WHERE", pananglitan "n=$1" o "by_n=$1 AND ... ORDER BY n DESC LIMIT 1"
func findReport(q Querier, tail string, args ...any) (*Report, error) {
	row := q.QueryRow("SELECT "+reportCols+" FROM reports WHERE "+tail, args...)
	var r Report
	if err := row.Scan(reportDest(&r)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

func listReports(q Querier) ([]*Report, error) {
	rows, err := q.Query("SELECT " + reportCols + " FROM reports ORDER BY n")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Report
	for rows.Next() {
		var r Report
		if err := rows.Scan(reportDest(&r)...); err != nil {
			return nil, err
		}
		out = append(out, &r)
	}
	return out, rows.Err()
}

func pubReport(r *Report) map[string]any {
	return map[string]any{
		"id": fmt.Sprintf("RR-%03d", r.N), "sid": r.SID, "when": r.WhenTxt, "place": r.Place, "reason": r.Reason,
		"symptoms": r.Symptoms, "actions": r.Actions, "response": r.Response, "referred": r.Referred,
		"notes": r.Notes, "t": r.T, "by": r.ByTxt, "status": r.Status, "assessment": nullable(r.Assessment),
		"assessedBy": nullable(r.AssessedBy), "assessedAt": nullable(r.AssessedAt),
	}
}

// ===========================================================================
// REQUEST (password request)
// ===========================================================================

// Request — usa ka laray sa `requests` table.
type Request struct {
	N         int
	AccountN  int
	Name      string
	IDNo      string
	Role      string
	Email     string
	At        string
	T         int64
	Status    string
	Handled   sql.NullString
}

// ang "at" naka-quote kay keyword kini sa SQL
const requestCols = `n, account_n, name, idno, role, email, "at", t, status, handled`

func requestDest(r *Request) []any {
	return []any{&r.N, &r.AccountN, &r.Name, &r.IDNo, &r.Role, &r.Email, &r.At, &r.T, &r.Status, &r.Handled}
}

func findRequest(q Querier, where string, args ...any) (*Request, error) {
	row := q.QueryRow("SELECT "+requestCols+" FROM requests WHERE "+where, args...)
	var r Request
	if err := row.Scan(requestDest(&r)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

func listRequests(q Querier) ([]*Request, error) {
	rows, err := q.Query("SELECT " + requestCols + " FROM requests ORDER BY n")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Request
	for rows.Next() {
		var r Request
		if err := rows.Scan(requestDest(&r)...); err != nil {
			return nil, err
		}
		out = append(out, &r)
	}
	return out, rows.Err()
}

func pubRequest(r *Request) map[string]any {
	return map[string]any{
		"id": fmt.Sprintf("PR-%03d", r.N), "uid": fmt.Sprintf("U-%03d", r.AccountN), "name": r.Name, "idno": r.IDNo,
		"role": r.Role, "email": r.Email, "at": r.At, "t": r.T, "status": r.Status, "handled": nullable(r.Handled),
	}
}

// ===========================================================================
// LOGS (access logs — append-only)
// ===========================================================================

// addLog — dugangan og usa ka linya ang access logs. (Ang database mismo dili mobalibad sa pag-edit/delete sa logs.)
func addLog(q Querier, who, role, act, rec string, ok bool) error {
	if rec == "" {
		rec = "—"
	}
	okNum := 0
	if ok {
		okNum = 1
	}
	_, err := q.Exec("INSERT INTO logs(when_txt,t,who,role,act,rec,ok) VALUES($1,$2,$3,$4,$5,$6,$7)",
		stamp(), nowMs(), clean(who, 120), role, clean(act, 100), clean(rec, 200), okNum)
	return err
}

// listLogs — ang pinakabag-ong logs (limit = kadaghan), nga hurot gikan sa bag-o paingon sa daan.
func listLogs(q Querier, limit int) ([]map[string]any, error) {
	rows, err := q.Query("SELECT when_txt, who, role, act, rec, ok FROM logs ORDER BY n DESC LIMIT $1", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var when, who, role, act, rec string
		var ok int
		if err := rows.Scan(&when, &who, &role, &act, &rec, &ok); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"when": when, "who": who, "role": role, "act": act, "rec": rec, "ok": ok != 0})
	}
	return out, rows.Err()
}
