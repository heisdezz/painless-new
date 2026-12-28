package app

import (
	"net"
	"net/http"
	"testing"

	"painless-new/internal/domain"
)

func TestAppMobileSyncServer(t *testing.T) {
	dir := t.TempDir()
	a := New(Options{Detector: stubDetector{list: []domain.DriveInfo{{
		ID: dir, Name: "D", Type: domain.DriveTypeExternal, Path: dir,
	}}}})
	defer a.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	a.SelectDrive(domain.DriveInfo{ID: dir, Name: "D", Type: domain.DriveTypeExternal, Path: dir})
	a.SetMobileSyncPort(port)

	// Enable the session-volatile toggle.
	a.SetMobileSyncEnabled(true)
	if a.mobile.URL() == "" {
		t.Fatal("expected mobile sync server URL after enable")
	}
	base := a.mobile.URL()

	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest("GET", base+"/api/health", nil)
	req.Header.Set("Authorization", "Bearer "+a.mobile.Token())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status: %d", resp.StatusCode)
	}

	// Wrong token must be rejected.
	req2, _ := http.NewRequest("GET", base+"/api/albums", nil)
	req2.Header.Set("Authorization", "Bearer wrong")
	resp2, err := client.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp2.StatusCode)
	}

	// Library listing with the token.
	req3, _ := http.NewRequest("GET", base+"/api/albums", nil)
	req3.Header.Set("Authorization", "Bearer "+a.mobile.Token())
	resp3, err := client.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("albums status: %d", resp3.StatusCode)
	}

	// Disabling stops the server.
	a.SetMobileSyncEnabled(false)
	if a.mobile.URL() != "" {
		t.Fatalf("expected server stopped, url=%s", a.mobile.URL())
	}
}

// Regression (BUG-004): settings wiring captures a.mobile.Token as a
// method value; the server must exist before initSettings runs, or the
// pairing dialog panics on a nil receiver when it reads the token.
func TestAppMobileServerInitializedBeforeSettingsWiring(t *testing.T) {
	a := New(Options{})
	defer a.Close()
	if a.mobile == nil {
		t.Fatal("mobile server nil after New: settings method values captured a nil receiver")
	}
	if tok := a.mobile.Token(); tok == "" {
		t.Fatal("expected auto-generated token after New")
	}
	qr, err := a.mobilePairingQR()
	if err != nil || len(qr) == 0 {
		t.Fatalf("pairing QR after New: len=%d err=%v", len(qr), err)
	}
}

func TestAppMobileSyncPortSyncAndRestart(t *testing.T) {
	freePort := func() int {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		p := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		return p
	}
	port1, port2 := freePort(), freePort()
	dir := t.TempDir()

	a := New(Options{Detector: stubDetector{list: []domain.DriveInfo{{
		ID: dir, Name: "D", Type: domain.DriveTypeExternal, Path: dir,
	}}}})
	defer a.Close()

	a.SelectDrive(domain.DriveInfo{ID: dir, Name: "D", Type: domain.DriveTypeExternal, Path: dir})
	a.SetMobileSyncPort(port1)
	a.SetMobileSyncEnabled(true)
	if got := a.mobile.Port(); got != port1 {
		t.Fatalf("running port = %d, want %d", got, port1)
	}

	// Changing port while running must restart the listener on the new port.
	a.SetMobileSyncPort(port2)
	if got := a.mobile.Port(); got != port2 {
		t.Fatalf("restarted port = %d, want %d", got, port2)
	}

	// Re-selecting the drive must apply the saved custom port to the server.
	a.DisconnectDrive()
	a.SelectDrive(domain.DriveInfo{ID: dir, Name: "D", Type: domain.DriveTypeExternal, Path: dir})
	if got := a.mobile.Port(); got != port2 {
		t.Fatalf("reattached port = %d, want %d", got, port2)
	}
	a.SetMobileSyncEnabled(true)
	if got := a.mobile.Port(); got != port2 {
		t.Fatalf("restarted after reattach port = %d, want %d", got, port2)
	}
}
