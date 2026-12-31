package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"strings"

	"github.com/pkg/errors"
)

// The RAM probe requests each chunk on a raw USB stream. It never controls
// the source offsets or lengths. Stop on the first unexpected result.
func streamVerifier(in io.Reader, out io.Writer, packet []byte) error {
	const key = 256
	const header = 128
	const overhead = key + 3*header
	if len(packet) <= overhead || (len(packet)-overhead)%2 != 0 {
		return errors.New("invalid USB fixture size")
	}
	size := (len(packet) - overhead) / 2
	for _, offset := range []int{key + header, key + 2*header + size} {
		if int(binary.LittleEndian.Uint32(packet[offset+16:])) != size {
			return errors.New("fixture size differs from manifest")
		}
	}
	scanner := bufio.NewScanner(in)
	expect := func(want string, n int) error {
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				return err
			}
			return io.ErrUnexpectedEOF
		}
		got := scanner.Text()
		if strings.HasPrefix(want, "SIGNED bytes=") {
			got, _, _ = strings.Cut(got, " ms=")
		}
		if got != want {
			return errors.Errorf("expected %q, received %q", want, got)
		}
		if n == 0 {
			return nil
		}
		written, err := out.Write(packet[:n])
		if err != nil {
			return err
		}
		if written != n {
			return io.ErrShortWrite
		}
		packet = packet[n:]
		return nil
	}
	if err := expect("SIGNED key", key); err != nil {
		return err
	}
	if err := expect("SIGNED header 0", header); err != nil {
		return err
	}
	if err := expect("SIGNED signature rejected", 0); err != nil {
		return err
	}
	for i := 1; i <= 2; i++ {
		if err := expect(fmt.Sprintf("SIGNED header %d", i), header); err != nil {
			return err
		}
		for offset := 0; offset < size; {
			n := min(2048, size-offset)
			if err := expect(fmt.Sprintf("SIGNED data %d %d", offset, n), n); err != nil {
				return err
			}
			offset += n
		}
		if err := expect(fmt.Sprintf("SIGNED bytes=%d verified=%d", size, i-1), 0); err != nil {
			return err
		}
	}
	return expect("SIGNED result=1", 0)
}
