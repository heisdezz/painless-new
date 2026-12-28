package mobilesync

import (
	"strconv"

	"github.com/skip2/go-qrcode"
)

// PairingURL returns the LAN base URL for the given port.
func PairingURL(port int) string {
	return "http://127.0.0.1:" + strconv.Itoa(port) + "/"
}

// GeneratePairingQR renders the pairing URL as a PNG image.
func GeneratePairingQR(text string) ([]byte, error) {
	return qrcode.Encode(text, qrcode.Medium, 1)
}
