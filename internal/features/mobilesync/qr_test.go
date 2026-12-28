package mobilesync

import (
	"testing"
)

func TestPairingURL(t *testing.T) {
	if got := PairingURL(51790); got != "http://127.0.0.1:51790/" {
		t.Fatalf("PairingURL: %q", got)
	}
}

func TestGeneratePairingQR(t *testing.T) {
	png, err := GeneratePairingQR(PairingURL(51790))
	if err != nil {
		t.Fatal(err)
	}
	if len(png) < 8 || png[0] != 0x89 || png[1] != 'P' || png[2] != 'N' || png[3] != 'G' {
		t.Fatalf("not a PNG: %v", png[:4])
	}
}

func TestEnsureToken(t *testing.T) {
	a := EnsureToken("")
	if a == "" {
		t.Fatal("token empty")
	}
	if got := EnsureToken(a); got != a {
		t.Fatalf("EnsureToken should keep current: %q", got)
	}
}
