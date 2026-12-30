//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package adminsock

import "errors"

func lockSocket(string) (func() error, error) {
	return nil, errors.New("admin Unix socket locking is unavailable on this platform")
}
