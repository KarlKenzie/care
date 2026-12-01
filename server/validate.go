// validate.go — ang mga pagsusi sa input (ngalan, username, Gmail, password, phone).
// Ang matag function mo-return og text nga mensahe kung naay sayop, o "" (bakante) kung husto.
package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	usernameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{3,40}$`)
	gmailRe    = regexp.MustCompile(`^[a-z0-9.]+@gmail\.com$`)
	digitsRe   = regexp.MustCompile(`^[0-9]+$`)
	hasDigitRe = regexp.MustCompile(`[0-9]`)
)

// nameProblem — letra ra ang pwede sa ngalan (dugangan og space ' . -)
func nameProblem(v, label string) string {
	v = collapseSpaces(strings.TrimSpace(v))
	if v == "" {
		return label + " is required."
	}
	if utf8.RuneCountInString(v) > 60 {
		return label + " is too long."
	}
	for _, c := range v {
		if c == ' ' || c == '\'' || c == '.' || c == '-' {
			continue
		}
		if !unicode.IsLetter(c) && !unicode.IsMark(c) {
			return label + ": letters only. Numbers and symbols are not allowed."
		}
	}
	return ""
}

// usernameProblem — 3 hangtod 40 ka letra/numero/tulbok/dash/underscore
func usernameProblem(v string) string {
	if !usernameRe.MatchString(v) {
		return "Username must be 3–40 characters: letters, numbers, dot, dash or underscore."
	}
	return ""
}

// gmailProblem — kinahanglan Gmail gyud (name@gmail.com)
func gmailProblem(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if !gmailRe.MatchString(v) {
		return "Enter a valid Gmail address (example: name@gmail.com)."
	}
	local := strings.SplitN(v, "@", 2)[0]
	if len(local) < 6 || len(local) > 30 || local[0] == '.' || local[len(local)-1] == '.' || strings.Contains(local, "..") {
		return "That Gmail address is not valid."
	}
	return ""
}

// emailKey — ang Gmail wala'y labot sa dots, busa ang j.doe@gmail.com ug jdoe@gmail.com PAREHAS nga mailbox.
// Kini nga "key" ang gamiton sa pag-check sa duplicate.
func emailKey(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	local, domain, _ := strings.Cut(v, "@")
	if domain == "gmail.com" || domain == "googlemail.com" {
		local = strings.ReplaceAll(local, ".", "")
		domain = "gmail.com"
	}
	return local + "@" + domain
}

// passwordProblem — labing menos 6 ka letra, naay letra, ug naay numero.
func passwordProblem(v any) string {
	s, isString := v.(string)
	if isString && utf8.RuneCountInString(s) > 200 {
		return "That password is too long."
	}
	var need []string
	if !isString || utf8.RuneCountInString(s) < 6 {
		need = append(need, "at least 6 characters")
	}
	hasLetter := false
	for _, c := range s {
		if unicode.IsLetter(c) {
			hasLetter = true
			break
		}
	}
	if !isString || !hasLetter {
		need = append(need, "a letter")
	}
	if !isString || !hasDigitRe.MatchString(s) {
		need = append(need, "a number")
	}
	if len(need) == 0 {
		return ""
	}
	return "Your password still needs " + strings.Join(need, " and ") + "."
}

// phoneProblem — Emergency contact: numero ra. Philippine mobile = 11 ka numero nga nagsugod sa 09.
func phoneProblem(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "Enter the emergency contact number."
	}
	if !digitsRe.MatchString(v) {
		return "Emergency contact must contain numbers only (no letters, spaces, dashes or +)."
	}
	if len(v) != 11 || !strings.HasPrefix(v, "09") {
		return "Enter a valid 11-digit mobile number that starts with 09 (example: 09171234567)."
	}
	rest := v[2:]
	allSame := true
	for i := 1; i < len(rest); i++ {
		if rest[i] != rest[0] {
			allSame = false
			break
		}
	}
	if allSame {
		return "That contact number does not look real. Please check it."
	}
	return ""
}
