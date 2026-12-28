package mobilesync

import (
	"net/url"
	"strconv"

	"github.com/skip2/go-qrcode"
)

// PairingScheme is the custom URI scheme encoded in the pairing QR so mobile
// camera scanners launch the Painless app directly.
const PairingScheme = "painless"

// PairingURL returns the HTTP LAN pairing URL for the given port: the host's
// primary private LAN address (loopback fallback) with the pairing token
// as a query parameter when non-empty.
func PairingURL(port int, token string) string {
	hostport, err := LANAddress(port)
	if err != nil {
		hostport = "127.0.0.1:" + strconv.Itoa(port)
	}
	u := "http://" + hostport + "/"
	if token != "" {
		u += "?token=" + url.QueryEscape(token)
	}
	return u
}

// PairingURI returns the custom-scheme deep link for QR pairing:
// painless://pair?url=http://<lan-ip>:<port>&token=<token>
func PairingURI(port int, token string) string {
	hostport, err := LANAddress(port)
	if err != nil {
		hostport = "127.0.0.1:" + strconv.Itoa(port)
	}
	q := url.Values{}
	q.Set("url", "http://"+hostport)
	if token != "" {
		q.Set("token", token)
	}
	return (&url.URL{
		Scheme:   PairingScheme,
		Host:     "pair",
		RawQuery: q.Encode(),
	}).String()
}

// GeneratePairingQR renders the pairing URL or URI as a PNG image.
func GeneratePairingQR(text string) ([]byte, error) {
	return qrcode.Encode(text, qrcode.Medium, 1)
}
