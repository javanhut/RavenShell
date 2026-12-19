package readline

import (
	"bytes"
	"os"
	"syscall"
	"unsafe"
)

func openPty() (user, tty *os.File, err error) {
	user, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	var name [128]byte
	if err = ioctl(user, syscall.TIOCPTYGRANT, nil); err == nil {
		if err = ioctl(user, syscall.TIOCPTYUNLK, nil); err == nil {
			err = ioctl(user, syscall.TIOCPTYGNAME, unsafe.Pointer(&name))
		}
	}
	if err == nil {
		tty, err = os.OpenFile(string(name[:bytes.IndexByte(name[:], 0)]), os.O_RDWR|syscall.O_NOCTTY, 0)
	}
	if err != nil {
		user.Close()
		return nil, nil, err
	}
	return user, tty, nil
}
