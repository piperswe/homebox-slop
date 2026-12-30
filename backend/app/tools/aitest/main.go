// Command aitest prints its loopback base URL and serves a scripted provider.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/ai/aitest"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	script := flag.String("script", "", "JSON file with Sequence and/or Stages")
	flag.Parse()
	p := new(aitest.Provider)
	if *script != "" {
		raw, err := os.ReadFile(*script)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, p); err != nil {
			return err
		}
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	fmt.Printf("http://%s/v1\n", ln.Addr())
	server := http.Server{Handler: p, ReadHeaderTimeout: 5 * time.Second}
	return server.Serve(ln)
}
