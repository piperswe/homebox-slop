package mailer

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// This is a local SMTP fixture only; neither real credentials nor a real
// delivery destination are used.
func smtpFixture(t *testing.T, secure bool) (string, int, *tls.Config, <-chan []string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	addr := listener.Addr().(*net.TCPAddr)
	var tlsConfig *tls.Config
	if secure {
		certServer := httptest.NewTLSServer(http.NotFoundHandler())
		t.Cleanup(certServer.Close)
		roots := x509.NewCertPool()
		roots.AddCert(certServer.Certificate())
		tlsConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
		listener = tls.NewListener(listener, certServer.TLS)
	}
	commands := make(chan []string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			commands <- nil
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		reader := bufio.NewReader(conn)
		_, _ = fmt.Fprint(conn, "220 localhost SMTP fixture\r\n")
		var seen []string
		defer func() { commands <- seen }()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			seen = append(seen, line)
			switch {
			case strings.HasPrefix(line, "EHLO"):
				_, _ = fmt.Fprint(conn, "250-localhost\r\n250 AUTH PLAIN\r\n")
			case strings.HasPrefix(line, "AUTH PLAIN"):
				_, _ = fmt.Fprint(conn, "235 authentication accepted\r\n")
			case strings.HasPrefix(line, "MAIL"), strings.HasPrefix(line, "RCPT"):
				_, _ = fmt.Fprint(conn, "250 OK\r\n")
			case line == "DATA":
				_, _ = fmt.Fprint(conn, "354 end data with dot\r\n")
				for {
					body, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					if strings.TrimSpace(body) == "." {
						break
					}
					seen = append(seen, strings.TrimSuffix(body, "\r\n"))
				}
				_, _ = fmt.Fprint(conn, "250 queued\r\n")
			case line == "QUIT":
				_, _ = fmt.Fprint(conn, "221 bye\r\n")
				return
			default:
				_, _ = fmt.Fprint(conn, "500 unexpected command\r\n")
			}
		}
	}()
	return addr.IP.String(), addr.Port, tlsConfig, commands
}

func testSMTPMessage() *Message {
	return NewMessageBuilder().SetFrom("Fixture sender", "sender@example.test").
		SetTo("Fixture receiver", "recipient@example.test").SetSubject("Fixture subject").SetBody("Fixture body").Build()
}

func TestSMTPTransportAuthlessAndImplicitTLS(t *testing.T) {
	for _, secure := range []bool{false, true} {
		host, port, config, commands := smtpFixture(t, secure)
		sender := &Mailer{Host: host, Port: port, From: "sender@example.test", ImplicitTLS: secure, tlsConfig: config}
		if secure {
			sender.Username = "fixture-user"
			sender.Password = "fixture-password"
		}
		require.True(t, sender.Ready())
		require.NoError(t, sender.Send(testSMTPMessage()))
		seen := <-commands
		if secure {
			require.Contains(t, strings.Join(seen, "\n"), "AUTH PLAIN")
		} else {
			require.NotContains(t, strings.Join(seen, "\n"), "AUTH PLAIN")
		}
		require.Contains(t, seen, "DATA")
		require.Contains(t, seen, "QUIT")
	}
}

func TestSMTPTransportDeadlineIncludesGreeting(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err == nil {
			defer func() { _ = conn.Close() }()
			_, _ = conn.Read(make([]byte, 1))
		}
	}()
	addr := listener.Addr().(*net.TCPAddr)
	m := &Mailer{Host: addr.IP.String(), Port: addr.Port, From: "sender@example.test", timeout: 100 * time.Millisecond}
	err = m.Send(testSMTPMessage())
	require.Error(t, err)
	var networkError net.Error
	require.ErrorAs(t, err, &networkError)
	require.True(t, networkError.Timeout())
	<-done
}
