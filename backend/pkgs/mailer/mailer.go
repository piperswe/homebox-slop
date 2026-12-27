// Package mailer provides a simple mailer for sending emails.
package mailer

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"time"
)

type Mailer struct {
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	From        string `json:"from,omitempty"`
	ImplicitTLS bool   `json:"implicitTLS,omitempty"`

	// Internal overrides for deterministic transport tests; not configuration.
	timeout   time.Duration
	tlsConfig *tls.Config
}

func (m *Mailer) Ready() bool {
	return m.Host != "" && m.Port > 0 && m.Port <= 65535 && m.From != "" &&
		((m.Username == "") == (m.Password == ""))
}

func (m *Mailer) server() string {
	return net.JoinHostPort(m.Host, strconv.Itoa(m.Port))
}

func (m *Mailer) Send(msg *Message) error {
	if !m.Ready() {
		return fmt.Errorf("SMTP configuration is incomplete")
	}

	header := make(map[string]string)
	header["From"] = msg.From.String()
	header["To"] = msg.To.String()
	header["Subject"] = mime.QEncoding.Encode("UTF-8", msg.Subject)
	header["MIME-Version"] = "1.0"
	header["Content-Type"] = "text/html; charset=\"utf-8\""
	header["Content-Transfer-Encoding"] = "base64"

	message := ""
	for k, v := range header {
		message += fmt.Sprintf("%s: %s\r\n", k, v)
	}
	message += "\r\n" + base64.StdEncoding.EncodeToString([]byte(msg.Body))

	timeout := m.timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", m.server())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	tlsConfig := &tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12}
	if m.tlsConfig != nil {
		tlsConfig = m.tlsConfig.Clone()
		tlsConfig.ServerName = m.Host
	}
	if m.ImplicitTLS || m.Port == 465 {
		secure := tls.Client(conn, tlsConfig)
		if err := secure.HandshakeContext(ctx); err != nil {
			return err
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if !m.ImplicitTLS && m.Port != 465 {
		if supported, _ := client.Extension("STARTTLS"); supported {
			if err := client.StartTLS(tlsConfig); err != nil {
				return err
			}
		}
	}
	if m.Username != "" {
		// PlainAuth refuses to send credentials over an unencrypted remote
		// connection. Authless, operator-configured relays remain supported.
		if err := client.Auth(smtp.PlainAuth("", m.Username, m.Password, m.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(m.From); err != nil {
		return err
	}
	if err := client.Rcpt(msg.To.Address); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write([]byte(message)); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}
