package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
)

// Only the captured V1.1.7 layout is in scope. Do not infer an empty
// selector from an unrecognized or partially written OTA record.
const (
	fresh uint32 = iota
	pending
	valid
	invalid
	aborted
)
const sector = 4096

func selection(seq, state uint32) []byte {
	entry := bytes.Repeat([]byte{0xff}, sector)
	binary.LittleEndian.PutUint32(entry, seq)
	binary.LittleEndian.PutUint32(entry[24:], state)
	binary.LittleEndian.PutUint32(entry[28:], crc32.Update(^uint32(0), crc32.IEEETable, entry[:4]))
	return entry
}

var errStockSelection = errors.New("expected the original valid stock selector and an erased second selector")

func stockSelected(data []byte) error {
	if len(data) != 2*sector || !bytes.Equal(data[:sector], selection(1, valid)) || bytes.Count(data[sector:], []byte{255}) != sector {
		return errStockSelection
	}
	return nil
}
