//go:build !linux

package discover

import (
	"errors"
	"os"
)

var errNoReplaceFallback = errors.New("no-replace rename unsupported on this platform")

func renameNoReplace(_, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return os.ErrExist
	}
	return errNoReplaceFallback
}
