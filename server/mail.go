// mail.go — pag-send sa username ug password ngadto sa Gmail sa user (SMTP o EmailJS).
// Ang mga key/password sa email naa ra sa server; dili makita sa browser.
package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MailResult — resulta sa pag-send.
//   OK=true,  Sent=true   -> napadala
//   OK=true,  Sent=false  -> wala pa na-set up ang email (ang admin mohatag sa password sa kamot)
//   OK=false              -> napakyas (tan-awa ang Error)
type MailResult struct {
	OK        bool
	Sent      bool
	Duplicate bool
	Error     string
}

var (
	recentMail     = map[string]time.Time{} // ang mga email nga gipadala karong bag-o
	recentMailLock sync.Mutex
)

// emailConfigured — na-set up ba ang SMTP o EmailJS?
func emailConfigured() bool {
	sm, ej := cfg.Email.SMTP, cfg.Email.EmailJS
	return (sm.Host != "" && sm.User != "" && sm.Password != "") ||
		(ej.ServiceID != "" && ej.TemplateID != "" && ej.PublicKey != "")
}

// forgetMail — kung napakyas ang pag-send, tangtangon sa listahan aron makasulay pag-usab.
func forgetMail(sig string) {
	recentMailLock.Lock()
	delete(recentMail, sig)
	recentMailLock.Unlock()
}

// sendCredentials — ipadala ang account details.
// Proteksyon sa doble nga click: parehas nga receiver + parehas nga rason + parehas nga password sulod sa 60 segundos
// = usa ra ka email. Ang bag-ong password kanunay napadala.
func sendCredentials(to, name, username, password, reason string) MailResult {
	if !emailConfigured() {
		return MailResult{OK: true, Sent: false}
	}

	sum := sha256.Sum256([]byte(password))
	sig := strings.ToLower(to) + "|" + reason + "|" + hex.EncodeToString(sum[:])

	recentMailLock.Lock()
	now := time.Now()
	for k, t := range recentMail {
		if now.Sub(t) > 60*time.Second {
			delete(recentMail, k)
		}
	}
	if _, already := recentMail[sig]; already {
		recentMailLock.Unlock()
		return MailResult{OK: true, Sent: true, Duplicate: true}
	}
	recentMail[sig] = now
	recentMailLock.Unlock()

	message := "Your CARE password was reset by the administrator."
	if reason == "new" {
		message = "Your CARE account has been created."
	}

	var err error
	sm, ej := cfg.Email.SMTP, cfg.Email.EmailJS
	if sm.Host != "" && sm.User != "" && sm.Password != "" {
		err = sendViaSMTP(sm, to, name, username, password, message)
	} else {
		err = sendViaEmailJS(ej, to, name, username, password, message)
	}
	if err != nil {
		forgetMail(sig)
		return MailResult{OK: false, Error: truncate(err.Error(), 200)}
	}
	return MailResult{OK: true, Sent: true}
}

// sendViaSMTP — pag-send gamit ang SMTP (pananglitan Gmail: smtp.gmail.com:587 + App password).
func sendViaSMTP(sm SMTPConfig, to, name, username, password, message string) error {
	from := sm.From
	if from == "" {
		from = sm.User
	}
	envelopeFrom := from
	if addr, err := mail.ParseAddress(from); err == nil {
		envelopeFrom = addr.Address
	}

	body := fmt.Sprintf("Hello %s,\n\n%s\n\nUsername: %s\nPassword: %s\n\nSign in, then change your password from Profile.\n\n— CARE, CTU Consolacion Campus\n",
		name, message, username, password)

	// Ang text himoong quoted-printable aron luwas ang mga espesyal nga letra (sama sa "—")
	var qp bytes.Buffer
	qw := quotedprintable.NewWriter(&qp)
	qw.Write([]byte(body))
	qw.Close()

	var msg bytes.Buffer
	msg.WriteString("From: " + from + "\r\n")
	msg.WriteString("To: " + to + "\r\n")
	msg.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", "CARE account — CTU Consolacion Campus") + "\r\n")
	msg.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	msg.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
	msg.Write(qp.Bytes())

	addr := net.JoinHostPort(sm.Host, strconv.Itoa(sm.Port))
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	var conn net.Conn
	var err error
	if sm.SSL {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: sm.Host})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return errors.New("No internet connection.")
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))

	c, err := smtp.NewClient(conn, sm.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()

	if !sm.SSL {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("The mail server does not support STARTTLS.")
		}
		if err = c.StartTLS(&tls.Config{ServerName: sm.Host}); err != nil {
			return err
		}
	}
	if err = c.Auth(smtp.PlainAuth("", sm.User, sm.Password, sm.Host)); err != nil {
		return err
	}
	if err = c.Mail(envelopeFrom); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return errors.New("The mail server refused that address.")
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err = w.Write(msg.Bytes()); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	c.Quit()
	return nil
}

// sendViaEmailJS — pag-send gamit ang EmailJS REST API.
func sendViaEmailJS(ej EmailJSConfig, to, name, username, password, message string) error {
	payload := map[string]any{
		"service_id":  ej.ServiceID,
		"template_id": ej.TemplateID,
		"user_id":     ej.PublicKey,
		"template_params": map[string]any{
			"to_email": to, "to_name": name, "username": username, "password": password,
			"message": message, "system_name": "CARE - CTU Consolacion Campus",
		},
	}
	if ej.PrivateKey != "" {
		payload["accessToken"] = ej.PrivateKey
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", "https://api.emailjs.com/api/v1.0/email/send", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "CARE-server/1.0")

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("No internet connection.")
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	txt, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
	msg := strings.TrimSpace(string(txt))
	if msg == "" {
		msg = fmt.Sprintf("Error %d", resp.StatusCode)
	}
	return errors.New(msg)
}
