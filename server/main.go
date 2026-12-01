// main.go — ang pultahan sa CARE server.
// Dinhi magsugod ang program: mo-basa og settings, mo-connect sa PostgreSQL (Neon), unya mo-open sa web server.
package main

import (
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Mga global nga gigamit sa tibuok program (usa ra ka kopya matag usa).
var (
	cfg       *Config        // ang settings (gikan sa server-config.json + environment variables)
	rootDir   string         // ang folder sa project (diin naa ang index.html, css, js ...)
	tz        *time.Location // ang timezone para sa petsa/oras sa logs (Philippines = UTC+8)
	db        *sql.DB        // ang koneksyon (pool) padung sa PostgreSQL / Neon
	dummyHash string         // peke nga hash; gamit sa login aron parehas ang kadugayon bisan wala ang user
)

func main() {
	var err error

	// 1) Pangitaa ang project folder
	rootDir, err = findRoot()
	if err != nil {
		fatal(err)
	}

	// 2) Basaha ang settings
	cfg, err = loadConfig()
	if err != nil {
		fatal(fmt.Errorf("Config error: %w", err))
	}
	tz = time.FixedZone("care", int(cfg.TimezoneHours*3600))

	// 3) I-connect sa database ug himoa ang mga table kung wala pa
	if err = initDB(); err != nil {
		fatal(err)
	}

	// 4) I-open ang web server
	srv := &http.Server{
		Addr:              net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
		Handler:           withLogging(http.HandlerFunc(handleRequest)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	printBanner()
	if err = srv.ListenAndServe(); err != nil {
		fatal(err)
	}
}

// fatal — i-print ang error ug undangon ang program.
func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// findRoot — pangitaon ang folder diin naa ang index.html.
// Una ang current folder (diin gi-run ang command), unya ang folder sa executable.
func findRoot() (string, error) {
	if env := os.Getenv("CARE_ROOT"); env != "" {
		return filepath.Abs(env)
	}
	var candidates []string
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, wd)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Dir(exe))
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "index.html")); err == nil {
			resolved, err := filepath.EvalSymlinks(dir)
			if err != nil {
				return dir, nil
			}
			return resolved, nil
		}
	}
	return "", fmt.Errorf("Can't find index.html. Run the server from the project folder (the one that has index.html), or set CARE_ROOT")
}

// printBanner — ipakita sa terminal kung asa i-open ang website.
func printBanner() {
	fmt.Printf("\n  CARE is running.\n\n")
	fmt.Printf("    This computer :  http://localhost:%d/\n", cfg.Port)
	if ip := lanIP(); ip != "" && (cfg.Host == "0.0.0.0" || cfg.Host == "") {
		fmt.Printf("    Other devices :  http://%s:%d/   (same Wi-Fi / network)\n", ip, cfg.Port)
	}
	fmt.Printf("    Administrator :  /admin/\n")
	fmt.Printf("    Database      :  PostgreSQL  %s\n", safeURL(cfg.DatabaseURL))
	if emailConfigured() {
		fmt.Printf("    E-mail        :  ON\n\n")
	} else {
		fmt.Printf("    E-mail        :  NOT set up (admin will see new passwords on screen)\n\n")
	}
}

// lanIP — ang IP address sa kompyuter sa sulod sa Wi-Fi/network (wala'y gipadala nga data).
func lanIP() string {
	conn, err := net.Dial("udp", "10.255.255.255:1")
	if err != nil {
		return ""
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return addr.IP.String()
	}
	return ""
}
