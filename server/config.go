// config.go — ang mga settings sa server ug ang mga dili mausab nga listahan (roles, programs, ug uban pa).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// SMTPConfig — settings para sa pag-send og email gamit ang SMTP / Gmail.
type SMTPConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	From     string `json:"from"`
	SSL      bool   `json:"ssl"`
}

// EmailJSConfig — settings para sa EmailJS (alternatibo sa SMTP).
type EmailJSConfig struct {
	ServiceID  string `json:"service_id"`
	TemplateID string `json:"template_id"`
	PublicKey  string `json:"public_key"`
	PrivateKey string `json:"private_key"`
}

// EmailConfig — ang duha ka paagi sa pag-send og email.
type EmailConfig struct {
	EmailJS EmailJSConfig `json:"emailjs"`
	SMTP    SMTPConfig    `json:"smtp"`
}

// Config — tanang settings. Ang `json:"..."` mao ang ngalan sa field sa server-config.json.
type Config struct {
	Host             string      `json:"host"`              // 0.0.0.0 = pwede maabot gikan sa ubang device
	Port             int         `json:"port"`              // ang port (Render mohatag niini pinaagi sa PORT)
	DatabaseURL      string      `json:"database_url"`      // postgresql://USER:PASSWORD@HOST:PORT/DATABASE
	TimezoneHours    float64     `json:"timezone_hours"`    // 8 = Philippines (UTC+8)
	CookieSecure     any         `json:"cookie_secure"`     // "auto" | true | false
	TrustProxy       bool        `json:"trust_proxy"`       // true kung naa sa luyo sa Render/Nginx
	AdminPassword    string      `json:"admin_password"`    // optional: password sa unang admin
	Pbkdf2Iterations int         `json:"pbkdf2_iterations"` // kadaghan sa "rounds" sa password hashing
	Email            EmailConfig `json:"email"`
}

// defaultConfig — ang default nga mga value kung wala'y gisulat sa file o environment.
func defaultConfig() *Config {
	return &Config{
		Host:             "0.0.0.0",
		Port:             8000,
		DatabaseURL:      "postgresql://postgres@localhost:5432/care",
		TimezoneHours:    8,
		CookieSecure:     "auto",
		TrustProxy:       false,
		Pbkdf2Iterations: 600000,
		Email:            EmailConfig{SMTP: SMTPConfig{Port: 587}},
	}
}

// loadConfig — basahon ang server-config.json (kung naa), dayon ang environment variables nga mo-override niini.
func loadConfig() (*Config, error) {
	c := defaultConfig()

	path := os.Getenv("CARE_CONFIG")
	if path == "" {
		path = filepath.Join(rootDir, "server-config.json")
	}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, c); err != nil {
			return nil, fmt.Errorf("server-config.json is not valid: %w", err)
		}
	case !os.IsNotExist(err):
		return nil, err
	}

	// Environment variables (gigamit sa Render / Neon / Railway) — mas lig-on kaysa sa file
	if v := os.Getenv("PORT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("PORT is not a number: %q", v)
		}
		c.Port = n
	}
	if v := os.Getenv("CARE_HOST"); v != "" {
		c.Host = v
	}
	if v := os.Getenv("DATABASE_URL"); v != "" {
		c.DatabaseURL = v
	}
	if v := os.Getenv("CARE_DATABASE_URL"); v != "" { // mas lig-on kaysa DATABASE_URL
		c.DatabaseURL = v
	}
	if v := os.Getenv("CARE_ADMIN_PASSWORD"); v != "" {
		c.AdminPassword = v
	}
	if v := os.Getenv("CARE_TRUST_PROXY"); v != "" {
		c.TrustProxy = v == "1"
	}
	// E-mail (EmailJS / SMTP) gikan sa environment variables — gamiton kini sa Render kay ang server-config.json wala ma-upload.
	for env, dst := range map[string]*string{
		"EMAILJS_SERVICE_ID":  &c.Email.EmailJS.ServiceID,
		"EMAILJS_TEMPLATE_ID": &c.Email.EmailJS.TemplateID,
		"EMAILJS_PUBLIC_KEY":  &c.Email.EmailJS.PublicKey,
		"EMAILJS_PRIVATE_KEY": &c.Email.EmailJS.PrivateKey,
		"SMTP_HOST":           &c.Email.SMTP.Host,
		"SMTP_USER":           &c.Email.SMTP.User,
		"SMTP_PASSWORD":       &c.Email.SMTP.Password,
		"SMTP_FROM":           &c.Email.SMTP.From,
	} {
		if v := os.Getenv(env); v != "" {
			*dst = v
		}
	}
	if v := os.Getenv("SMTP_PORT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("SMTP_PORT is not a number: %q", v)
		}
		c.Email.SMTP.Port = n
	}
	if v := os.Getenv("SMTP_SSL"); v != "" {
		c.Email.SMTP.SSL = v == "1"
	}
	if v := os.Getenv("CARE_PBKDF2_ITER"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("CARE_PBKDF2_ITER is not a number: %q", v)
		}
		c.Pbkdf2Iterations = n
	}
	return c, nil
}

// ---------------------------------------------------------------------------
// Mga listahan nga gigamit sa pag-check sa input (dili ni mausab samtang nag-run)
// ---------------------------------------------------------------------------
var (
	depts              = []string{"Campus Safety Office", "University Clinic", "MIS Office"}
	roles              = []string{"SQRT", "CLINIC", "ADMIN"}
	programs           = []string{"BAPOS", "BSIT", "BSBA", "BSHM", "BEED", "BSED-ENG", "BSED-FIL", "BSED-MATH"}
	blocks             = []string{"1A", "1B", "2A", "2B", "3A", "3B", "3C", "4A", "4B"}
	years              = []string{"1st Year", "2nd Year", "3rd Year", "4th Year"}
	idPrefix           = map[string]string{"SQRT": "SQRT", "CLINIC": "CLN", "ADMIN": "ADM"}
	loggableFromClient = []string{"Searched students", "Viewed record"} // ang browser pwede ra mo-log niini
)

const (
	sessionIdleS int64 = 2 * 3600  // 2 ka oras nga walay gihimo = mag-sign out
	sessionMaxS  int64 = 12 * 3600 // 12 ka oras maximum bisan active
	maxBody            = 64 * 1024 // pinakadako nga request body (bytes)
)