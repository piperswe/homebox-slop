package probeimage

import "testing"

func TestRead(t *testing.T) {
	for _, code := range []string{"012345", "678901"} {
		if got, ok := Read(Draw(code)); !ok || got != code {
			t.Fatal(got)
		}
	}
	if _, ok := Read([]byte("broken")); ok {
		t.Fatal("accepted broken image")
	}
}
