package mobilesync

import "testing"

func TestStopURL(t *testing.T) {
	s := NewServer(Config{Port: 0, Token: "t"})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	u := s.URL()
	if u == "" {
		t.Fatal("no url")
	}
	s.Stop()
	if s.URL() != "" {
		t.Fatalf("url after stop: %s", s.URL())
	}
}
