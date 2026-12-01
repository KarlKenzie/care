// queries.go — gagmay nga helper para sa pagtawag sa database.
package main

import "database/sql"

// Querier — bisan unsa nga kasangkapan nga makatawag og SQL: ang `db` (usa ka query) o ang `tx` (sulod sa transaction).
// Tungod niini, parehas ra ang function bisan gamiton sulod o gawas sa transaction.
type Querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// scanner — parehas nga mabasa sa usa ka laray (*sql.Row) ug sa daghang laray (*sql.Rows).
type scanner interface {
	Scan(dest ...any) error
}

// rowExists — naa bang bisan usa ka laray nga motakdo? Pananglitan: rowExists(db, "SELECT 1 FROM accounts WHERE n=$1", 5)
func rowExists(q Querier, query string, args ...any) (bool, error) {
	var found bool
	err := q.QueryRow("SELECT EXISTS ("+query+")", args...).Scan(&found)
	return found, err
}

// countRows — ang bisan unsa nga "SELECT COUNT(*) ..." himoong numero.
func countRows(q Querier, query string, args ...any) (int, error) {
	var n int
	err := q.QueryRow(query, args...).Scan(&n)
	return n, err
}
