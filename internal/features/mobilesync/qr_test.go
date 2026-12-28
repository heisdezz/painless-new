package mobilesync

import (
	"net"
	"net/url"
	"strings"
	"testing"
)

func TestPairingURL(t *testing.T) {
	got := PairingURL(51790, "")
	if got == "http://127.0.0.1:51790/" {
		// Loopback is only correct as a fallback when the host has no
		// LAN address; on a networked host the URL must be reachable.
		if _, err := LANAddress(51790); err == nil {
			t.Fatalf("PairingURL fell back to loopback despite a LAN address: %q", got)
		}
	} else if want := "http://"; got[:len(want)] != want {
		t.Fatalf("PairingURL: %q", got)
	}
	withToken := PairingURL(51790, "tok-123")
	if !strings.Contains(withToken, ":51790/") || !strings.Contains(withToken, "token=tok-123") {
		t.Fatalf("PairingURL with token: %q", withToken)
	}
	if strings.Contains(got, "token=") {
		t.Fatalf("PairingURL without token must not carry one: %q", got)
	}
}

func TestLANAddress(t *testing.T) {
	addr, err := LANAddress(51790)
	if err != nil {
		t.Skipf("no LAN address on this host: %v", err)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port != "51790" {
		t.Fatalf("LANAddress = %q (err %v)", addr, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() {
		t.Fatalf("LANAddress host %q must be a routable LAN IP", host)
	}
}

func TestPairingURI(t *testing.T) {
	raw := PairingURI(51790, "tok-123")
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse PairingURI %q: %v", raw, err)
	}
	if u.Scheme != PairingScheme || u.Host != "pair" {
		t.Fatalf("unexpected scheme/host in %q", raw)
	}
	baseURL := u.Query().Get("url")
	if !strings.HasPrefix(baseURL, "http://") || !strings.HasSuffix(baseURL, ":51790") {
		t.Fatalf("unexpected url param %q in %q", baseURL, raw)
	}
	if got := u.Query().Get("token"); got != "tok-123" {
		t.Fatalf("token param = %q, want tok-123", got)
	}

	noTok, err := url.Parse(PairingURI(51790, ""))
	if err != nil {
		t.Fatal(err)
	}
	if noTok.Query().Has("token") {
		t.Fatalf("PairingURI without token must omit token param: %q", noTok.String())
	}
}

func TestGeneratePairingQR(t *testing.T) {
	png, err := GeneratePairingQR(PairingURI(51790, "tok"))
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
