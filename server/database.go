// database.go — koneksyon sa PostgreSQL (Neon), transactions, ug ang pagsugod sa database.
package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const (
	schemaLockID = 727001 // advisory lock: usa ra ka proseso ang maghimo sa mga table kung sabay-sabay mag-start
	writeLockID  = 727002 // advisory lock: usa ra ka write transaction matag higayon
)

// openDB — maghimo og "pool" sa koneksyon padung sa PostgreSQL gamit ang database_url.
func openDB() (*sql.DB, error) {
	pgCfg, err := pgx.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("the database_url is not valid: %w", err)
	}
	// DescribeExec: luwas kini bisan naay connection pooler (sama sa Neon "-pooler") ug husto ang type sa citext.
	pgCfg.DefaultQueryExecMode = pgx.QueryExecModeDescribeExec
	pgCfg.ConnectTimeout = 10 * time.Second

	pool := stdlib.OpenDB(*pgCfg)
	pool.SetMaxOpenConns(10)
	pool.SetMaxIdleConns(5)
	pool.SetConnMaxLifetime(30 * time.Minute)
	pool.SetConnMaxIdleTime(2 * time.Minute) // ang Neon mag-sleep kung walay gamit, busa ayaw pagpabilin og tigulang nga koneksyon
	return pool, nil
}

// safeURL — ang address sa database nga walay password (luwas i-print).
var (
	urlPasswordRe   = regexp.MustCompile(`(://[^:/@]*:)[^@]*@`)
	paramPasswordRe = regexp.MustCompile(`(password\s*=\s*)\S+`)
)

func safeURL(url string) string {
	url = urlPasswordRe.ReplaceAllString(url, "${1}****@")
	return paramPasswordRe.ReplaceAllString(url, "${1}****")
}

// waitForDB — maghulat hangtod mo-answer ang database (ang Neon mahimong mogahin og pipila ka segundo kung nag-sleep).
func waitForDB() error {
	var err error
	for attempt := 1; attempt <= 6; attempt++ {
		if err = db.Ping(); err == nil {
			return nil
		}
		time.Sleep(3 * time.Second)
	}
	return err
}

// initDB — gitawag kausa sa pagsugod: connect, himoa ang tables, limpyohi ang tigulang, ug himoa ang unang admin.
func initDB() error {
	var err error
	db, err = openDB()
	if err != nil {
		return err
	}
	if err = waitForDB(); err != nil {
		return fmt.Errorf("\n  Can't connect to PostgreSQL.\n    Address : %s\n    Reason  : %v\n\n"+
			"  Check: 1) the database (Neon) is running   2) DATABASE_URL / server-config.json -> \"database_url\" is right\n",
			safeURL(cfg.DatabaseURL), err)
	}
	if err = createSchema(); err != nil {
		return fmt.Errorf("\n  Could not create the tables: %v\n"+
			"  (If it mentions \"citext\": run  CREATE EXTENSION citext;  once as the owner of this database.)\n", err)
	}

	// Limpyohi ang mga tigulang nga data
	if _, err = db.Exec("DELETE FROM accounts WHERE pending=1"); err != nil { // account nga napunog tungod sa crash
		return err
	}
	if _, err = db.Exec("DELETE FROM idempotency WHERE created < $1", nowMs()-24*3600*1000); err != nil {
		return err
	}
	if _, err = db.Exec("DELETE FROM throttle WHERE t < $1", nowMs()-3600*1000); err != nil {
		return err
	}
	if _, err = db.Exec("DELETE FROM sessions WHERE created < $1", time.Now().Unix()-sessionMaxS); err != nil {
		return err
	}

	dummyHash = hashPassword("dummy-password-for-timing")

	// Kung wala pay account, himoa ang unang admin gikan sa seed/accounts.json
	total, err := countRows(db, "SELECT COUNT(*) FROM accounts")
	if err != nil {
		return err
	}
	if total == 0 {
		if err = withTx(seedAdmin); err != nil {
			return err
		}
	}
	return nil
}

// createSchema — himoa ang mga table kung wala pa. Luwas i-run kausa o makaduha.
func createSchema() error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // kung naay sayop, i-cancel tanan (walay epekto kung na-commit na)

	if _, err = tx.Exec(fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", schemaLockID)); err != nil {
		return err
	}
	for _, stmt := range schemaStatements {
		if _, err = tx.Exec(stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// withTx — modagan sa `fn` sulod sa USA ka transaction (tanan mag-succeed, o tanan i-cancel kung naay error).
// Usa ra ka write transaction ang molihok matag higayon (advisory lock), busa ang
// "susiha dayon i-insert" luwas gihapon bisan sabay-sabay ang daghang click.
func withTx(fn func(tx *sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err = tx.Exec("SET LOCAL lock_timeout = '15s'"); err != nil { // dili mag-hulat sa kahangtoran
		tx.Rollback()
		return err
	}
	if _, err = tx.Exec(fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", writeLockID)); err != nil {
		tx.Rollback()
		return err
	}
	if err = fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// resetSequences — pagkahuman sa pag-insert nga naay klaro nga `n`, ipahiuli ang counter sa PostgreSQL
// sa labing dako nga `n`, aron ang sunod nga bag-ong laray dili mo-duplicate sa ID.
// (`tables` gikan ra sa code, dili sa user.)
func resetSequences(q Querier, tables []string) error {
	for _, t := range tables {
		query := fmt.Sprintf("SELECT setval(pg_get_serial_sequence('%s','n'), COALESCE((SELECT MAX(n) FROM %s), 1), "+
			"(SELECT COUNT(*) > 0 FROM %s))", t, t, t)
		if _, err := q.Exec(query); err != nil {
			return err
		}
	}
	return nil
}

// seedAccount — usa ka account sulod sa seed/accounts.json
type seedAccount struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	First  string `json:"first"`
	Last   string `json:"last"`
	User   string `json:"user"`
	Role   string `json:"role"`
	IDNo   string `json:"idno"`
	Dept   string `json:"dept"`
	Email  string `json:"email"`
	Status string `json:"status"`
	Made   string `json:"made"`
	Salt   string `json:"salt"`
	Hash   string `json:"hash"`
}

// seedAdmin — himoon ang unang administrator gikan sa seed/accounts.json (kung bag-ong database).
func seedAdmin(tx *sql.Tx) error {
	data, err := os.ReadFile(filepath.Join(rootDir, "seed", "accounts.json"))
	if err != nil {
		return fmt.Errorf("can't read seed/accounts.json: %w", err)
	}
	var seed struct {
		Accounts []seedAccount `json:"accounts"`
	}
	if err = json.Unmarshal(data, &seed); err != nil {
		return fmt.Errorf("seed/accounts.json is not valid: %w", err)
	}

	for _, a := range seed.Accounts {
		// Kung naay CARE_ADMIN_PASSWORD, gamiton kini para sa admin; kung wala, ang hash sa seed file.
		stored := fmt.Sprintf("legacy_sha256$%s$%s", a.Salt, a.Hash)
		if cfg.AdminPassword != "" && a.Role == "ADMIN" {
			stored = hashPassword(cfg.AdminPassword)
		}
		parts := strings.Split(a.ID, "-")
		if len(parts) < 2 {
			return fmt.Errorf("seed account has a bad id: %q", a.ID)
		}
		n, err := strconv.Atoi(parts[1])
		if err != nil {
			return fmt.Errorf("seed account has a bad id: %q", a.ID)
		}
		_, err = tx.Exec(
			"INSERT INTO accounts(n,first,last,name,username,username_key,role,idno,dept,email,email_key,status,last_in,made,pw_hash)"+
				" VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)",
			n, a.First, a.Last, a.Name, a.User, strings.ToLower(a.User), a.Role, a.IDNo, a.Dept,
			a.Email, emailKey(a.Email), a.Status, "Never", a.Made, stored)
		if err != nil {
			return err
		}
	}
	// klaro ang `n` nga gi-insert, busa i-sync ang counter
	if err = resetSequences(tx, []string{"accounts"}); err != nil {
		return err
	}
	fmt.Println("  First run: created the administrator account from seed/accounts.json")
	return nil
}
