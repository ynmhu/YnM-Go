// ╔══════════════════════════════════════════════════════════
// ║                      YnM-Go IRC Bot
// ║        Modern, többhálózatos IRC-bot Go nyelven
// ╠══════════════════════════════════════════════════════════
// ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║
// ║  🌐 https://ynm.hu        – YnM főoldal
// ║  🤖 https://ynm-go.ynm.hu – Bot oldala és dokumentáció
// ║  🐳 https://bot.ynm.hu    – Docker verzió panelje
// ║  🧪 https://demo.ynm.hu   – Online demo
// ║  📊 https://uptime.ynm.hu – Bot uptime rangsor
// ║  💬 https://forum.ynm.hu  – Hivatalos fórum
// ║  🗂️ https://git.ynm.hu/markus/YnM-Go – Forráskód
// ║
// ║  Az YnM-Go rendszert Márkus építette és irányítja,
// ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ║
// ║  Minden jog fenntartva. A kód Márkus tulajdona;
// ║  terjesztése vagy módosítása csak a szerző írásos
// ║  engedélyével engedélyezett.
// ╚══════════════════════════════════════════════════════════

package YnMModule

import (
	"crypto/tls"
	"fmt"
	"git.ynm.hu/markus/YnM-Go/YnMConfig"
	"gopkg.in/yaml.v3"
	"io/ioutil"
	"mime"
	"net"
	"net/smtp"
	"strings"
)

type SMTPConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	TLS      string `yaml:"tls"`  // none | starttls | tls (üres = tls, régi viselkedés)
	From     string `yaml:"from"` // feladó (üres = user)
}

var SMTP SMTPConfig

// LoadSMTPConfig betölti az SMTP beállításokat a YAML fájlból
func LoadSMTPConfig(path string) error {
	data, err := ioutil.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read config file: %w", err)
	}

	config := struct {
		SMTP SMTPConfig `yaml:"smtp"`
	}{}

	err = yaml.Unmarshal(data, &config)
	if err != nil {
		return fmt.Errorf("failed to parse YAML: %w", err)
	}

	SMTP = config.SMTP
	return nil
}

// SendEmailInsecure elküld egy e-mailt, és elfogadja a self-signed tanúsítványt
func SendEmail(cfg *YnMConfig.Config, to, subject, body string) error {
	addr := net.JoinHostPort(cfg.SMTP.Host, fmt.Sprintf("%d", cfg.SMTP.Port))
	auth := smtp.PlainAuth("", cfg.SMTP.User, cfg.SMTP.Password, cfg.SMTP.Host)

	tlsConfig := &tls.Config{
		InsecureSkipVerify: true, // figyelem: nem biztonságos éles környezetben
		ServerName:         cfg.SMTP.Host,
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.SMTP.TLS))
	if mode == "" {
		mode = "tls" // régi viselkedés: implicit TLS
	}
	var conn net.Conn
	var err error
	if mode == "tls" {
		conn, err = tls.Dial("tcp", addr, tlsConfig)
	} else {
		conn, err = net.Dial("tcp", addr)
	}
	if err != nil {
		fmt.Printf("[DEBUG SendEmail] connection failed: %v\n", err)
		return err
	}
	client, err := smtp.NewClient(conn, cfg.SMTP.Host)
	if err == nil && mode == "starttls" {
		err = client.StartTLS(tlsConfig)
	}
	if err != nil {
		fmt.Printf("[DEBUG SendEmail] SMTP client creation failed: %v\n", err)
		return err
	}
	defer client.Quit()

	// Authentikáció
	if err := client.Auth(auth); err != nil {
		fmt.Printf("[DEBUG SendEmail] SMTP auth failed: %v\n", err)
		return err
	}

	// Feladó és címzett beállítása
	from := cfg.SMTP.From
	if from == "" {
		from = cfg.SMTP.User
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}

	// Üzenet küldése
	w, err := client.Data()
	if err != nil {
		return err
	}
	msg := []byte(fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		from, to, mime.QEncoding.Encode("UTF-8", subject), body))
	_, err = w.Write(msg)
	if err != nil {
		return err
	}
	w.Close()

	fmt.Printf("[DEBUG SendEmail] Email sent successfully\n")
	return nil
}
