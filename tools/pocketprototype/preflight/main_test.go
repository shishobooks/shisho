package main

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func testFlash() []byte {
	data := bytes.Repeat([]byte{0xff}, 16<<20)
	for _, start := range []int{0, 0x10000} {
		img := data[start : start+80]
		clear(img)
		img[0], img[1], img[12], img[23] = 0xe9, 1, 9, 1
		img[28] = 4
		copy(img[32:], []byte{1, 2, 3, 4})
		img[47] = 0xef ^ 1 ^ 2 ^ 3 ^ 4
		digest := sha256.Sum256(img[:48])
		copy(img[48:], digest[:])
	}
	// One populated and one erased OTA slot.
	for i, name := range []string{"ota_0", "ota_1"} {
		entry := data[0x8000+i*32:][:32]
		clear(entry)
		entry[0], entry[1], entry[3] = 0xaa, 0x50, byte(16+i)
		binary.LittleEndian.PutUint32(entry[4:], uint32((i+1)<<16))
		binary.LittleEndian.PutUint32(entry[8:], 0x10000)
		copy(entry[12:], name)
	}
	data[0x8040], data[0x8041] = 0xeb, 0xeb
	checksumTable(data)
	return data
}

func checksumTable(data []byte) {
	check := md5.Sum(data[0x8000:0x8040])
	copy(data[0x8050:], check[:])
}

func TestBackupPair(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	data := testFlash()
	require.NoError(t, os.WriteFile(a, data, 0600))
	require.NoError(t, os.Link(a, b))
	_, err := verify(a, b)
	require.ErrorContains(t, err, "same file")
	require.NoError(t, os.Remove(b))
	require.NoError(t, os.WriteFile(b, data[:len(data)-1], 0600))
	_, err = verify(a, b)
	require.ErrorContains(t, err, "16 MiB")
	require.NoError(t, os.WriteFile(b, data, 0600))
	result, err := verify(a, b)
	require.NoError(t, err)
	require.Equal(t, sha256.Sum256(data), result.hash)
	require.Len(t, result.partitions, 2)
	require.Equal(t, "ota_0", result.partitions[0].label)
	require.Equal(t, uint64(0x20000), result.partitions[1].start)
	require.True(t, result.partitions[0].validApp)
	require.False(t, result.partitions[1].validApp)
	data[len(data)-1] ^= 1
	require.NoError(t, os.WriteFile(b, data, 0600))
	_, err = verify(a, b)
	require.ErrorContains(t, err, "differ")
}

func TestUnrecognizedFlash(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func([]byte)
	}{
		{"blank", func(d []byte) { clear(d) }},
		{"wrong chip", func(d []byte) { d[12] = 0 }},
		{"bad loader checksum", func(d []byte) { d[47]++ }},
		{"bad table digest", func(d []byte) { d[0x8050]++ }},
		{"missing table footer", func(d []byte) { d[0x8040] = 0xff }},
		{"outside flash", func(d []byte) { d[0x8027] = 0xff; checksumTable(d) }},
		{"overlap", func(d []byte) { d[0x8026] = 1; checksumTable(d) }},
		{"empty slot size", func(d []byte) { d[0x802a] = 0; checksumTable(d) }},
		{"bad app hash", func(d []byte) { d[0x10030]++ }},
		{"oversized segment", func(d []byte) { d[0x1001f] = 0xff }},
		{"no app", func(d []byte) { clear(d[0x10000:]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := testFlash()
			tc.change(data)
			_, err := inspect(data)
			require.Error(t, err)
		})
	}
}

func TestSlotComparison(t *testing.T) {
	t.Parallel()
	stock := testFlash()
	parts, err := inspect(stock)
	require.NoError(t, err)
	parts = append(parts, partition{label: "otadata", kind: 1, start: 0xe000, end: 0x10000})
	copy(stock[0xe000:], selection(1, valid))
	ram := bytes.Clone(stock[0x10000:0x10050])
	app := bytes.Clone(ram)
	binary.LittleEndian.PutUint32(app[24:], 0x3c0b0020)
	binary.LittleEndian.PutUint32(app[32:], 0xabcd5432)
	app[47] = 0xef ^ 0x32 ^ 0x54 ^ 0xcd ^ 0xab
	digest := sha256.Sum256(app[:48])
	copy(app[48:], digest[:])
	table := bytes.Clone(stock[tableStart : tableStart+0xc00])
	require.NoError(t, compareSlot(stock, parts, table, app))
	require.ErrorContains(t, compareSlot(stock, parts, table, ram), "flash application")
	clear(stock[0x20000:0x30000])
	require.NoError(t, compareSlot(stock, parts, table, app))
	require.ErrorContains(t, compareSlot(stock, parts, table, make([]byte, 0x10001)), "too large")
	require.ErrorContains(t, compareSlot(stock, parts, table, app[:40]), "app image")
	require.ErrorContains(t, compareSlot(stock, parts, table[:64], app), "table")
	stock[0x23456] = 1
	require.ErrorContains(t, compareSlot(stock, parts, table, app), "occupied")
	stock[0x23456] = 0
	table[100] ^= 1
	require.ErrorContains(t, compareSlot(stock, parts, table, app), "table")
	table[100] ^= 1
	parts[0].validApp = false
	require.ErrorContains(t, compareSlot(stock, parts, table, app), "stock")
}

func TestSlotNeedsStockSelection(t *testing.T) {
	t.Parallel()
	d := testFlash()
	parts, err := inspect(d)
	require.NoError(t, err)
	app := bytes.Clone(d[0x10000:0x10050])
	binary.LittleEndian.PutUint32(app[24:], 0x3c0b0020)
	binary.LittleEndian.PutUint32(app[32:], 0xabcd5432)
	app[47] = 0xef ^ 0x32 ^ 0x54 ^ 0xcd ^ 0xab
	sum := sha256.Sum256(app[:48])
	copy(app[48:], sum[:])
	check := func() error { return compareSlot(d, parts, d[tableStart:tableStart+0xc00], app) }
	require.ErrorContains(t, check(), "OTA metadata")
	parts = append(parts, partition{label: "otadata", kind: 1, start: 0xe000, end: 0x10000})
	require.ErrorContains(t, check(), "stock selector")
	copy(d[0xe000:], selection(1, valid))
	require.NoError(t, check())
	copy(d[0xf000:], selection(2, pending))
	require.ErrorContains(t, check(), "stock selector")
}
