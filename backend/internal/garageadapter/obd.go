package garageadapter

import (
	"bufio"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
)

// ReadStoredCodes performs one ELM327 scan on a dedicated serial connection
// with a read timeout. It selects ISO 15765-4 CAN (11-bit IDs, 500 kbit/s).
// Only this fixed initialization sequence and mode 03 go over the wire.
func ReadStoredCodes(ctx context.Context, port io.ReadWriter, now time.Time) (garage.ConnectorDiagnostics, error) {
	input := bufio.NewReader(port)
	for _, command := range [...]string{"ATZ", "ATE0", "ATL0", "ATS1", "ATH1", "ATD0", "ATCAF1", "ATCFC1", "ATTP6"} {
		reply, err := elmExchange(ctx, port, input, command)
		if err != nil {
			return garage.ConnectorDiagnostics{}, err
		}
		if (command == "ATZ" && !strings.HasPrefix(reply, "ELM327")) || (command != "ATZ" && reply != "OK") {
			return garage.ConnectorDiagnostics{}, ErrSourceReply
		}
	}
	reply, err := elmExchange(ctx, port, input, "03")
	if err != nil {
		return garage.ConnectorDiagnostics{}, err
	}
	codes, err := parseStoredCodes(reply)
	return garage.ConnectorDiagnostics{ObservedAt: now.UTC(), Codes: codes}, err
}

func elmExchange(ctx context.Context, port io.Writer, input *bufio.Reader, command string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	message := command + "\r"
	if n, err := io.WriteString(port, message); err != nil || n != len(message) {
		return "", ErrSourceConnect
	}
	var reply strings.Builder
	for reply.Len() < 4096 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		b, err := input.ReadByte()
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", ctxErr
			}
			return "", ErrSourceConnect
		}
		if b == '>' {
			out := strings.TrimSpace(reply.String())
			lines := strings.Split(strings.ReplaceAll(out, "\r", "\n"), "\n")
			if strings.TrimSpace(lines[0]) == command {
				lines = lines[1:]
			}
			return strings.TrimSpace(strings.Join(lines, "\n")), nil
		}
		reply.WriteByte(b)
	}
	return "", ErrSourceReply
}

func parseStoredCodes(reply string) ([]string, error) {
	codes := []string{}
	type pending struct {
		payload []byte
		length  int
		next    byte
	}
	frames := make(map[uint64]pending)
	received := false
	for _, line := range strings.Split(reply, "\n") {
		line = strings.TrimSpace(line)
		switch line {
		case "", "SEARCHING...":
			continue
		case "NO DATA", "UNABLE TO CONNECT", "CAN ERROR":
			return nil, garage.ErrConnectorSignal
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || len(fields[0]) != 3 {
			return nil, ErrSourceReply
		}
		id, idErr := strconv.ParseUint(fields[0], 16, 11)
		data, dataErr := hex.DecodeString(strings.Join(fields[1:], ""))
		if idErr != nil || id < 0x7e8 || id > 0x7ef || dataErr != nil || len(data) < 2 || len(data) > 8 {
			return nil, ErrSourceReply
		}
		state, waiting := frames[id]
		var payload []byte
		switch data[0] >> 4 {
		case 0:
			length := int(data[0] & 15)
			if waiting || length < 2 || length > len(data)-1 {
				return nil, ErrSourceReply
			}
			payload = data[1 : 1+length]
		case 1:
			length := int(data[0]&15)<<8 | int(data[1])
			if waiting || len(data) != 8 || length < 8 || length > 2+2*garage.MaxConnectorDiagnosticCodes {
				return nil, ErrSourceReply
			}
			frames[id] = pending{data[2:], length, 1}
			continue
		case 2:
			if !waiting || state.next != data[0]&15 {
				return nil, ErrSourceReply
			}
			needed := state.length - len(state.payload)
			state.payload = append(state.payload, data[1:1+min(needed, len(data)-1)]...)
			if len(state.payload) < state.length {
				if len(data) != 8 {
					return nil, ErrSourceReply
				}
				state.next = (state.next + 1) & 15
				frames[id] = state
				continue
			}
			payload = state.payload
			delete(frames, id)
		default:
			return nil, ErrSourceReply
		}
		var err error
		codes, err = appendStoredCodes(codes, payload)
		if err != nil {
			return nil, ErrSourceReply
		}
		received = true
	}
	if len(frames) != 0 || !received {
		return nil, ErrSourceReply
	}
	slices.Sort(codes)
	codes = slices.Compact(codes)
	if len(codes) > garage.MaxConnectorDiagnosticCodes {
		return nil, ErrSourceReply
	}
	return codes, nil
}

func appendStoredCodes(codes []string, payload []byte) ([]string, error) {
	if len(payload) < 2 || payload[0] != 0x43 || len(payload) != 2+2*int(payload[1]) {
		return nil, ErrSourceReply
	}
	for i := 2; i < len(payload); i += 2 {
		hi, lo := payload[i], payload[i+1]
		if hi == 0 && lo == 0 {
			return nil, ErrSourceReply
		}
		codes = append(codes, fmt.Sprintf("%c%d%X%02X", "PCBU"[hi>>6], (hi>>4)&3, hi&15, lo))
	}
	return codes, nil
}
