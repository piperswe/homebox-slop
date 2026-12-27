package main

import "testing"

func TestHealthcheckURL(t *testing.T) {
	const origin = "http://127.0.0.1:7745"
	tests := []struct {
		name string
		base string
		args []string
		want string
	}{
		{name: "root", base: "/", want: origin + "/api/v1/status"},
		{name: "base path", base: "/homebox/", want: origin + "/homebox/api/v1/status"},
		{name: "explicit URL", base: "homebox", args: []string{"http://localhost:8080/status"}, want: "http://localhost:8080/status"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := healthcheckURL(tt.base, tt.args); got != tt.want {
				t.Errorf("healthcheck URL = %q, want %q", got, tt.want)
			}
		})
	}
}
