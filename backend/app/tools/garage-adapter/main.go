package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/garageadapter"
	"go.bug.st/serial"
)

type adapterConfig struct {
	HomeBoxURL   string                   `json:"homeboxUrl"`
	HomeBoxGrant string                   `json:"homeboxGrant"`
	BMW          garageadapter.BMWConsent `json:"bmw"`
	OBD          struct {
		Device string `json:"device"`
		Baud   int    `json:"baud"`
	} `json:"obd"`
}

func main() {
	if err := command(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func command() error {
	configPath := flag.String("config", "", "Path to private local JSON configuration")
	mode := flag.String("source", "", "Source to read (bmw or obd)")
	submit := flag.Bool("submit", false, "Send the selected source sample to the bound HomeBox item")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return run(ctx, *configPath, *mode, *submit, os.Stdout)
}

func loadConfig(path string) (adapterConfig, error) {
	var config adapterConfig
	file, err := os.Open(path)
	if err != nil {
		return config, errors.New("cannot open local adapter configuration")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > 4096 {
		return config, errors.New("adapter configuration must be a private local file of at most 4096 bytes")
	}
	decoder := json.NewDecoder(io.LimitReader(file, 4097))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return config, errors.New("invalid adapter configuration JSON")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return config, errors.New("invalid adapter configuration JSON")
	}
	return config, nil
}

func run(ctx context.Context, configPath, mode string, submit bool, output io.Writer) error {
	if mode != "bmw" && mode != "obd" {
		return errors.New("select a source with -source bmw or -source obd")
	}
	config, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	var homebox garageadapter.HomeBox
	if submit {
		homebox, err = garageadapter.NewHomeBox(config.HomeBoxURL, config.HomeBoxGrant)
		if err != nil {
			return err
		}
	}
	now := time.Now()
	encoder := json.NewEncoder(output)
	var status string
	switch mode {
	case "bmw":
		budget, err := garageadapter.OpenBMWBudget(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = budget.Close() }()
		reading, err := garageadapter.NewBMW(budget).Read(ctx, config.BMW)
		if err != nil {
			return err
		}
		if !submit {
			return encoder.Encode(reading)
		}
		status, err = homebox.SubmitReading(ctx, reading)
		if err != nil {
			return err
		}
	case "obd":
		port, err := openOBDPort(config.OBD.Device, config.OBD.Baud)
		if err != nil {
			return err
		}
		defer func() { _ = port.Close() }()
		codes, err := garageadapter.ReadStoredCodes(ctx, port, now)
		if err != nil {
			return err
		}
		if !submit {
			return encoder.Encode(codes)
		}
		status, err = homebox.SubmitStoredCodes(ctx, codes)
		if err != nil {
			return err
		}
	}
	return encoder.Encode(struct {
		Status string `json:"status"`
	}{status})
}

type timedSerial struct{ serial.Port }

func (p timedSerial) Read(data []byte) (int, error) {
	n, err := p.Port.Read(data)
	if n == 0 && err == nil {
		return 0, io.ErrNoProgress
	}
	return n, err
}

func openOBDPort(device string, baud int) (timedSerial, error) {
	if device == "" || (baud != 9_600 && baud != 38_400 && baud != 115_200) {
		return timedSerial{}, garageadapter.ErrSourceConfig
	}
	port, err := serial.Open(device, &serial.Mode{BaudRate: baud, DataBits: 8, StopBits: serial.OneStopBit, Parity: serial.NoParity})
	if err != nil {
		return timedSerial{}, garageadapter.ErrSourceConnect
	}
	if port.SetReadTimeout(3*time.Second) != nil || port.ResetInputBuffer() != nil {
		_ = port.Close()
		return timedSerial{}, garageadapter.ErrSourceConnect
	}
	return timedSerial{port}, nil
}
