package garageadapter

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

type fixtureELM struct {
	reply    *strings.Reader
	commands []string
	codes    string
}

func (e *fixtureELM) Write(data []byte) (int, error) {
	command := string(data)
	e.commands = append(e.commands, command)
	reply := "OK\r>"
	switch command {
	case "ATZ\r":
		reply = "ATZ\r\rELM327 v2.3\r>"
	case "03\r":
		reply = e.codes + "\r>"
	}
	e.reply.Reset(reply)
	return len(data), nil
}

func (e *fixtureELM) Read(data []byte) (int, error) { return e.reply.Read(data) }

func TestELMReplay(t *testing.T) {
	now := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, transcript string
		want             []string
		err              error
	}{
		{"single and duplicate", "7E8 04 43 01 01 33 00 00 00\r7E9 04 43 01 01 33", []string{"P0133"}, nil},
		{"two ECUs", "7E8 10 08 43 03 01 33 81 00\r7E9 04 43 01 C1 00\r7E8 21 41 23 00 00 00 00 00", []string{"B0100", "C0123", "P0133", "U0100"}, nil},
		{"empty", "7E8 02 43 00", []string{}, nil},
		{"unsupported", "NO DATA", nil, garage.ErrConnectorSignal},
		{"unrelated signal", "7E8 04 41 0C 00 00", nil, ErrSourceReply},
		{"invalid count", "7E8 04 43 02 01 33", nil, ErrSourceReply},
		{"interrupted", "7E8 10 08 43 03 01 33 81 00", nil, ErrSourceReply},
		{"wrong sequence", "7E8 10 08 43 03 01 33 81 00\r7E8 22 41 23", nil, ErrSourceReply},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port := &fixtureELM{reply: strings.NewReader(""), codes: tc.transcript}
			sample, err := ReadStoredCodes(t.Context(), port, now)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.want, sample.Codes)
				require.Equal(t, now, sample.ObservedAt)
			}
			require.Equal(t, []string{"ATZ\r", "ATE0\r", "ATL0\r", "ATS1\r", "ATH1\r", "ATD0\r", "ATCAF1\r", "ATCFC1\r", "ATTP6\r", "03\r"}, port.commands)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	port := &fixtureELM{reply: strings.NewReader("")}
	_, err := ReadStoredCodes(ctx, port, now)
	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, port.commands)
}
