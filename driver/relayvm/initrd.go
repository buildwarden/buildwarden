// Package relayvm appends a file to an initramfs: what the drivers that boot the
// relay's VM directly (qemu, firecracker) put in it for one build.
package relayvm

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
)

// AppendFileCPIO writes base followed by a gzip'd newc cpio archive holding
// src at path (mode 0755).
func AppendFileCPIO(base, out, src, path string) error {
	dst, err := os.Create(out)
	if err != nil {
		return err
	}
	defer dst.Close()
	in, err := os.Open(base)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, in)
	in.Close()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(dst)
	if err := writeNewc(zw, path, 0o100755, data); err != nil {
		return err
	}
	if err := writeNewc(zw, "TRAILER!!!", 0, nil); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return dst.Close()
}

// writeNewc writes one SVR4 "newc" cpio entry.
func writeNewc(w io.Writer, name string, mode uint32, data []byte) error {
	nlink := 1
	if name == "TRAILER!!!" {
		nlink = 0
	}
	hdr := fmt.Sprintf("070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X",
		0, mode, 0, 0, nlink, 0, len(data), 0, 0, 0, 0, len(name)+1, 0)
	buf := append([]byte(hdr), name...)
	buf = append(buf, 0)
	buf = pad4(buf)
	if _, err := w.Write(buf); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	_, err := w.Write(make([]byte, (4-len(data)%4)%4))
	return err
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}
