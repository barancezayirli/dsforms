package support

import (
	"errors"
	"io"
	"syscall"
)

// FullDisk takes so many bytes for W and no more, as a disk does that is full then.
type FullDisk struct {
	W    io.Writer
	Left int
}

func (d *FullDisk) Write(b []byte) (n int, err error) {
	if len(b) <= d.Left {
		d.Left -= len(b)
		return d.W.Write(b)
	}
	n, err = d.W.Write(b[:d.Left])
	d.Left = 0
	return n, errors.Join(err, syscall.ENOSPC)
}
