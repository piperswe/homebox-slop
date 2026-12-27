package mailer

import (
	"encoding/base64"
	"io"
	"net/mail"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSMTPMessageHeadersAndMIMEBody(t *testing.T) {
	host, port, _, commands := smtpFixture(t, false)
	sender := &Mailer{Host: host, Port: port, From: "sender@example.test"}
	msg := testSMTPMessage()
	msg.Body = strings.Repeat("Synthetic unicode body \u03bb.\n", 200)
	require.NoError(t, sender.Send(msg))
	seen := <-commands
	require.Contains(t, seen, "MAIL FROM:<sender@example.test>")
	start, end := slices.Index(seen, "DATA"), slices.Index(seen, "QUIT")
	require.GreaterOrEqual(t, start, 0)
	require.Greater(t, end, start)
	message, err := mail.ReadMessage(strings.NewReader(strings.Join(seen[start+1:end], "\r\n") + "\r\n"))
	require.NoError(t, err)
	from, err := mail.ParseAddress(message.Header.Get("From"))
	require.NoError(t, err)
	require.Equal(t, "sender@example.test", from.Address)
	require.Equal(t, msg.From.Name, from.Name)
	encoded, err := io.ReadAll(message.Body)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSuffix(string(encoded), "\r\n"), "\r\n")
	for _, line := range lines {
		require.LessOrEqual(t, len(line), 76)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Join(lines, ""))
	require.NoError(t, err)
	require.Equal(t, msg.Body, string(decoded))
}

func TestSMTPRejectsInvalidOrMismatchedSender(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Message)
		want   string
	}{
		{"mismatch", func(msg *Message) { msg.From.Address = "other@example.test" }, "message sender must match"},
		{"invalid from", func(msg *Message) { msg.From.Address = "sender@example.test\r\nX-Fixture: unexpected" }, "invalid message sender"},
		{"invalid to", func(msg *Message) { msg.To.Address = "recipient@example.test\r\nX-Fixture: unexpected" }, "invalid message recipient"},
		{"invalid sender display name", func(msg *Message) { msg.From.Name = "Fixture\r\nUnexpected" }, "invalid message sender"},
		{"invalid recipient display name", func(msg *Message) { msg.To.Name = "Fixture\r\nUnexpected" }, "invalid message recipient"},
		{"invalid subject", func(msg *Message) { msg.Subject = "Fixture\r\nUnexpected" }, "invalid message subject"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, port, _, _ := smtpFixture(t, false)
			sender := &Mailer{Host: host, Port: port, From: "sender@example.test"}
			msg := testSMTPMessage()
			tc.mutate(msg)
			require.ErrorContains(t, sender.Send(msg), tc.want)
		})
	}
}

func TestSMTPServerIPv6(t *testing.T) {
	require.Equal(t, "[::1]:587", (&Mailer{Host: "::1", Port: 587}).server())
}
