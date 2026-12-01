// util.go — gagmay nga helper nga gigamit sa daghang lugar (oras, paglimpyo sa text, token ug uban pa).
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var monthNames = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

// spaceRun — duha o labaw pa nga sunod-sunod nga space (aron himoong usa ra)
var spaceRun = regexp.MustCompile(`[\s\p{Z}]{2,}`)

// nowMs — karon nga oras sa milliseconds.
func nowMs() int64 {
	return time.Now().UnixMilli()
}

// stamp — ang petsa/oras sa text, pananglitan "30 Nov 2026, 3:05 PM" (gamit ang timezone sa settings).
func stamp() string {
	d := time.Now().In(tz)
	h := d.Hour()
	ap := "AM"
	if h >= 12 {
		ap = "PM"
	}
	h = h % 12
	if h == 0 {
		h = 12
	}
	return fmt.Sprintf("%d %s %d, %d:%02d %s", d.Day(), monthNames[d.Month()-1], d.Year(), h, d.Minute(), ap)
}

// clean — limpyohon ang text gikan sa browser: tangtangon ang NUL, ang space sa kilid, ug limitahan ang gitas-on.
// (PostgreSQL dili modawat sa NUL character.)
func clean(v any, maxLen int) string {
	if v == nil {
		return ""
	}
	var s string
	switch t := v.(type) {
	case string:
		s = t
	case json.Number:
		s = t.String()
	default:
		s = fmt.Sprint(t)
	}
	s = strings.ReplaceAll(s, "\x00", "")
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > maxLen {
		r = r[:maxLen]
	}
	return string(r)
}

// asString — kuhaon ang text kung text gyud ang value; kung dili, bakante ("").
func asString(v any) string {
	s, _ := v.(string)
	return s
}

// collapseSpaces — ang daghang space himoong usa ra ("Juan   Dela" -> "Juan Dela").
func collapseSpaces(s string) string {
	return spaceRun.ReplaceAllString(s, " ")
}

// contains — naa ba ang text sa sulod sa listahan?
func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

// truncate — putlon ang text sa labing taas nga gidaghanon sa letra.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// sha — SHA-256 sa text, isulat isip hex (gamit sa session token ug idempotency).
func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// newToken — random nga token (32 bytes) para sa session cookie.
func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// idToN — himoong numero ang ID sa browser: "U-005" -> 5, "RR-012" -> 12. Kung sayop ang porma, 404.
func idToN(id, prefix string) (int, error) {
	re := regexp.MustCompile("^" + regexp.QuoteMeta(prefix) + `(\d{1,9})$`)
	m := re.FindStringSubmatch(id)
	if m == nil {
		return 0, apiErr(404, "Not found.")
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, apiErr(404, "Not found.")
	}
	return n, nil
}
