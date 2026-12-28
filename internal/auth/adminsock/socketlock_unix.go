//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package adminsock

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockSocket(path string) (func() error, error) {
	fd, err := unix.Open(path+".lock", unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path+".lock")
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = file.Close()
		return nil, errors.New("admin socket is already in use or cannot be locked")
	}
	return file.Close, nil
}
