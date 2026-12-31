package service

import (
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"os"
	"strings"
)

type Mailer struct {
	host, port, user, pass, from string
}

// NewMailer membaca SMTP_*; mengembalikan nil bila email belum diatur.
func NewMailer() *Mailer {
	m := &Mailer{
		host: strings.TrimSpace(os.Getenv("SMTP_HOST")),
		port: strings.TrimSpace(os.Getenv("SMTP_PORT")),
		user: strings.TrimSpace(os.Getenv("SMTP_USER")),
		// Google menampilkan sandi aplikasi dengan spasi.
		pass: strings.ReplaceAll(os.Getenv("SMTP_PASSWORD"), " ", ""),
		from: strings.TrimSpace(os.Getenv("SMTP_FROM")),
	}
	if m.host == "" || m.user == "" || m.pass == "" {
		return nil
	}
	if m.port == "" {
		m.port = "587"
	}
	if m.from == "" {
		m.from = m.user
	}
	return m
}

func (m *Mailer) Send(to, subject, body string) error {
	msg := fmt.Sprintf("From: EngCoach <%s>\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		m.from, to, mime.QEncoding.Encode("UTF-8", subject), strings.ReplaceAll(body, "\n", "\r\n"))
	auth := smtp.PlainAuth("", m.user, m.pass, m.host)
	if err := smtp.SendMail(net.JoinHostPort(m.host, m.port), auth, m.from, []string{to}, []byte(msg)); err != nil {
		return fmt.Errorf("gagal mengirim email: %w", err)
	}
	return nil
}
