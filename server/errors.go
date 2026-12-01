// errors.go — ang mga error nga mapadala balik sa browser (ug kung giunsa i-translate ang error sa database).
package main

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// ApiError — error nga naay HTTP status ug mensahe nga makita sa user (pananglitan 400 "Enter your username.").
// Sa Go walay "raise"; ang function mo-return og error, ug ang gamay nga `if err != nil` mo-ipasa niini paingon.
type ApiError struct {
	Status  int
	Message string
	Extra   map[string]any // dugang nga field sa JSON (pananglitan signedOut: true)
}

func (e *ApiError) Error() string { return e.Message }

// apiErr — dali nga paghimo og ApiError.
func apiErr(status int, message string) *ApiError {
	return &ApiError{Status: status, Message: message}
}

// isIntegrityError — nabalda ba ang UNIQUE / FOREIGN KEY sa database? (Pananglitan duplicate nga username.)
func isIntegrityError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "23")
}

// respondError — i-ubos ang bisan unsa nga error ngadto sa husto nga JSON response.
func respondError(ctx *Ctx, err error) {
	send := func(status int, message string) {
		writeJSON(ctx.W, ctx.R, status, map[string]any{"error": message}, ctx.cookies, nil)
	}

	// 1) Error nga atong gihimo (validation, 404, 409 ...)
	var ae *ApiError
	if errors.As(err, &ae) {
		payload := map[string]any{"error": ae.Message}
		for k, v := range ae.Extra {
			payload[k] = v
		}
		writeJSON(ctx.W, ctx.R, ae.Status, payload, ctx.cookies, nil)
		return
	}

	// 2) Error gikan sa PostgreSQL
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		class := ""
		if len(pgErr.Code) >= 2 {
			class = pgErr.Code[:2]
		}
		switch {
		case pgErr.Code == "P0001": // gikan sa trigger sa logs (dili pwede i-edit/i-delete)
			msg := pgErr.Message
			if msg == "" {
				msg = "Not allowed."
			}
			send(409, msg)
		case class == "23": // UNIQUE / FOREIGN KEY nga na-violate
			send(409, "That record already exists.")
		case class == "22": // pananglitan ang text naay dili madawat nga character
			send(400, "The request has characters that are not allowed.")
		case class == "08" || class == "40" || class == "53" || class == "55" || class == "57":
			// nawala ang connection / busy / lock timeout
			log.Printf("DB error: %v", err)
			send(503, "The database is busy. Please try again.")
		default:
			log.Printf("DB error: %v", err)
			send(500, "Something went wrong on the server.")
		}
		return
	}

	// 3) Dili maabot ang database (patay, nag-sleep, o nawala ang internet)
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		log.Printf("DB connect error: %v", err)
		send(503, "Cannot reach the database right now. Please try again.")
		return
	}

	// 4) Bisan unsa pa
	log.Printf("Server error: %v", err)
	send(500, "Something went wrong on the server.")
}

// errorf — ApiError nga naay format. Pananglitan: errorf(502, "Failed (%s)", reason)
func errorf(status int, format string, args ...any) *ApiError {
	return apiErr(status, fmt.Sprintf(format, args...))
}
