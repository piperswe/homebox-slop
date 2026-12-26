package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(healthcheckURL(os.Getenv("HBOX_WEB_APP_BASE"), os.Args[1:]))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		fmt.Fprintln(os.Stderr, "unexpected status:", resp.StatusCode)
		os.Exit(1)
	}
}

func healthcheckURL(base string, args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	base = strings.Trim(base, "/")
	if base != "" {
		base += "/"
	}
	return "http://127.0.0.1:7745/" + base + "api/v1/status"
}
