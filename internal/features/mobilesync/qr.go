package mobilesync

import (
	"net/url"
	"strconv"

	"github.com/skip2/go-qrcode"
)

// PairingURL returns the LAN pairing URL for the given port: the host's
// primary private LAN address (loopback fallback) with the pairing token
// as a query parameter when non-empty, so one QR scan gives a companion
// both the address and the credential it needs to authenticate.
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

// GeneratePairingQR renders the pairing URL as a PNG image.
func GeneratePairingQR(text string) ([]byte, error) {
	return qrcode.Encode(text, qrcode.Medium, 1)
}
