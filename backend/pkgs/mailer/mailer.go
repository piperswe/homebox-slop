// Package mailer provides a simple mailer for sending emails.
package mailer

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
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

	if msg == nil {
		return fmt.Errorf("SMTP message is required")
	}
	// The operator-configured sender is authoritative. Reject a mismatched
	// message identity instead of silently sending a different visible From.
	configuredFrom, err := parseMessageMailbox(m.From)
	if err != nil {
		return fmt.Errorf("invalid configured SMTP sender")
	}
	messageFrom, err := parseMessageMailbox(msg.From.Address)
	if err != nil || strings.ContainsAny(msg.From.Name, "\r\n") {
		return fmt.Errorf("invalid message sender")
	}
	if messageFrom != configuredFrom {
		return fmt.Errorf("message sender must match configured SMTP sender")
	}
	messageTo, err := parseMessageMailbox(msg.To.Address)
	if err != nil || strings.ContainsAny(msg.To.Name, "\r\n") {
		return fmt.Errorf("invalid message recipient")
	}
	if strings.ContainsAny(msg.Subject, "\r\n") {
		return fmt.Errorf("invalid message subject")
	}

	from := mail.Address{Name: msg.From.Name, Address: configuredFrom}
	to := mail.Address{Name: msg.To.Name, Address: messageTo}
	header := []string{
		"From: " + from.String(),
		"To: " + to.String(),
		"Subject: " + mime.QEncoding.Encode("UTF-8", msg.Subject),
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=\"utf-8\"",
		"Content-Transfer-Encoding: base64",
	}
	var message strings.Builder
	message.WriteString(strings.Join(header, "\r\n"))
	message.WriteString("\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(msg.Body))
	// MIME base64 lines contain at most 76 characters (RFC 2045), well
	// below SMTP DATA's 998-character text line limit. Break on the 4-byte
	// encoding boundary, and use SMTP's CRLF line terminator.
	for len(encoded) > 0 {
		n := min(len(encoded), 76)
		message.WriteString(encoded[:n])
		message.WriteString("\r\n")
		encoded = encoded[n:]
	}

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
	if err := client.Mail(envelopeAddress(configuredFrom)); err != nil {
		return err
	}
	if err := client.Rcpt(envelopeAddress(messageTo)); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write([]byte(message.String())); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}

// parseMessageMailbox validates the address before it can reach either the SMTP
// command stream or DATA headers. Never include the rejected value in errors.
func parseMessageMailbox(raw string) (string, error) {
	if strings.ContainsAny(raw, "\r\n") {
		return "", fmt.Errorf("invalid mailbox")
	}
	address, err := mail.ParseAddress(raw)
	if err != nil {
		return "", fmt.Errorf("invalid mailbox")
	}
	return address.Address, nil
}

// envelopeAddress serializes the same mailbox as a bare addr-spec, retaining
// any quoting needed by a local part but omitting the display name/brackets.
func envelopeAddress(address string) string {
	formatted := (&mail.Address{Address: address}).String()
	return strings.TrimSuffix(strings.TrimPrefix(formatted, "<"), ">")
}
