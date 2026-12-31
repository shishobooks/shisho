// Command preflight checks two local flash reads against the expected A4
// layout. It never opens a serial port or writes either backup.
package main

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/pkg/errors"
)

const (
	flashSize  = 16 << 20
	tableStart = 0x8000
)

type partition struct {
	label         string
	start, end    uint64
	kind, subtype byte
	validApp      bool
}

type report struct {
	hash       [32]byte
	partitions []partition
}

func main() {
	log.SetFlags(0)
	if len(os.Args) == 3 && os.Args[1] == "--stream-fixture" {
		packet, err := os.ReadFile(os.Args[2])
		if err != nil {
			log.Fatal(err)
		}
		if err := streamVerifier(os.Stdin, os.Stdout, packet); err != nil {
			log.Fatal(err)
		}
		log.Print("RAM verifier rejected the wrong key and damaged image and accepted the intact image.")
		return
	}
	if len(os.Args) == 5 && os.Args[1] == "--rehearse-stock" {
		pair, err := verify(os.Args[2], os.Args[3])
		if err != nil {
			log.Fatal(err)
		}
		backup, err := os.ReadFile(os.Args[2])
		if err != nil {
			log.Fatal(err)
		}
		if sha256.Sum256(backup) != pair.hash {
			log.Fatal("verified backup changed")
		}
		snapshot, err := os.ReadFile(os.Args[4])
		if err != nil {
			log.Fatal(err)
		}
		count, err := rehearseStock(backup, snapshot)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("Offline rehearsal would restore %d sectors. Second slot and private data untouched. No device or file was changed.\n", count)
		return
	}
	if len(os.Args) != 3 && len(os.Args) != 5 {
		log.Fatal("usage: mise pocket:a4:verify -- first.bin second.bin [partition-table.bin application.bin]")
	}
	result, err := verify(os.Args[1], os.Args[2], os.Args[3:]...)
	if err != nil {
		log.Fatal("Stop for manual review: ", err)
	}
	fmt.Printf("Two matching 16 MiB files. SHA-256 %x\n", result.hash)
	for _, p := range result.partitions {
		status := ""
		if p.kind == 0 {
			status = " (empty or unrecognized app)"
			if p.validApp {
				status = " (app checks passed)"
			}
		}
		fmt.Printf("offset=%#08x size=%#08x type=%02x/%02x label=%q%s\n", p.start, p.end-p.start, p.kind, p.subtype, p.label, status)
	}
	if len(os.Args) == 5 {
		fmt.Println("Build table and stock boot selection match. Application fits the blank second slot in the backup. No install was attempted.")
	}
	fmt.Println("Recognized ESP32-S3 bootloader, partition table and at least one application. A backup cannot verify live recovery.")
}

func verify(first, second string, build ...string) (report, error) {
	var hash [32]byte
	var previous os.FileInfo
	data := make([]byte, flashSize)
	for _, path := range []string{first, second} {
		info, err := os.Stat(path)
		if err != nil {
			return report{}, err
		}
		if !info.Mode().IsRegular() || info.Size() != flashSize {
			return report{}, errors.New("expected two regular 16 MiB files")
		}
		if previous != nil && os.SameFile(previous, info) {
			return report{}, errors.New("both paths point to the same file")
		}
		f, err := os.Open(path)
		if err != nil {
			return report{}, err
		}
		_, err = io.ReadFull(f, data)
		_ = f.Close()
		if err != nil {
			return report{}, err
		}
		sum := sha256.Sum256(data)
		if previous != nil && sum != hash {
			return report{}, errors.New("flash reads differ")
		}
		previous, hash = info, sum
	}
	partitions, err := inspect(data)
	if err != nil {
		return report{}, err
	}
	if len(build) == 2 {
		table, err := os.ReadFile(build[0])
		if err != nil {
			return report{}, err
		}
		app, err := os.ReadFile(build[1])
		if err != nil {
			return report{}, err
		}
		if err := compareSlot(data, partitions, table, app); err != nil {
			return report{}, err
		}
	} else if len(build) != 0 {
		return report{}, errors.New("provide both the partition table and application")
	}
	return report{hash, partitions}, nil
}

// Only compare an inspected snapshot. Matching metadata cannot prove
// rollback support or rule out changes since the snapshot was made.
func compareSlot(stock []byte, parts []partition, table, app []byte) error {
	if !bytes.Equal(stock[tableStart:tableStart+0xc00], table) {
		return errors.New("build partition table differs from backup")
	}
	var first, second partition
	var metadata bool
	for _, p := range parts {
		if p.kind == 1 && p.subtype == 0 {
			if metadata || p.start != 0xe000 || p.end != 0x10000 {
				return errors.New("unexpected OTA metadata layout")
			}
			metadata = true
		}
		if p.kind != 0 {
			continue
		}
		switch p.subtype {
		case 0x10:
			if first.end != 0 {
				return errors.New("duplicate stock slot")
			}
			first = p
		case 0x11:
			if second.end != 0 {
				return errors.New("duplicate second slot")
			}
			second = p
		default:
			return errors.New("unrecognized app slot")
		}
	}
	if !metadata {
		return errors.New("missing OTA metadata")
	}
	if err := stockSelected(stock[0xe000:0x10000]); err != nil {
		return err
	}
	if !first.validApp || second.end == 0 || second.start%0x10000 != 0 {
		return errors.New("expected intact stock app and aligned second OTA slot")
	}
	if uint64(len(app)) > second.end-second.start {
		return errors.New("application too large for second slot")
	}
	if !validImage(app) {
		return errors.New("invalid ESP32-S3 app image")
	}
	// RAM probes and bootloaders can also pass the image checksum. An
	// ESP-IDF flash application starts with an app descriptor in mapped DROM.
	addr := binary.LittleEndian.Uint32(app[24:])
	if addr < 0x3c000000 || addr >= 0x3e000000 || binary.LittleEndian.Uint32(app[28:]) < 4 ||
		binary.LittleEndian.Uint32(app[32:]) != 0xabcd5432 {
		return errors.New("expected an ESP-IDF flash application with a mapped descriptor")
	}
	slot := stock[second.start:second.end]
	if len(slot) == 0 || (slot[0] != 0 && slot[0] != 0xff) || bytes.Count(slot, slot[:1]) != len(slot) {
		return errors.New("second slot occupied or partially erased")
	}
	return nil
}

// Expect the conventional ESP-IDF table and its MD5 footer. A different
// table offset or an older table without a footer needs manual inspection.
func inspect(data []byte) ([]partition, error) {
	if len(data) != flashSize || !validImage(data[:tableStart]) {
		return nil, errors.New("unrecognized ESP32-S3 bootloader or flash size")
	}
	table := data[tableStart : tableStart+0xc00]
	var partitions []partition
	hasApp := false
	for pos := 0; pos < len(table); pos += 32 {
		entry := table[pos : pos+32]
		switch binary.LittleEndian.Uint16(entry) {
		case 0xebeb:
			check := md5.Sum(table[:pos])
			if !bytes.Equal(entry[2:16], bytes.Repeat([]byte{0xff}, 14)) || !bytes.Equal(check[:], entry[16:]) {
				return nil, errors.New("partition table checksum mismatch")
			}
			if !hasApp {
				return nil, errors.New("no intact ESP32-S3 application found")
			}
			return partitions, nil
		case 0x50aa:
			start := uint64(binary.LittleEndian.Uint32(entry[4:]))
			end := start + uint64(binary.LittleEndian.Uint32(entry[8:]))
			if start < tableStart+0x1000 || end <= start || end > flashSize {
				return nil, errors.New("invalid partition bounds")
			}
			for _, other := range partitions {
				if start < other.end && other.start < end {
					return nil, errors.New("overlapping partitions")
				}
			}
			app := entry[2] == 0 && validImage(data[start:end])
			hasApp = hasApp || app
			partitions = append(partitions, partition{
				label: string(bytes.TrimRight(entry[12:28], "\x00")),
				start: start, end: end, kind: entry[2], subtype: entry[3], validApp: app,
			})
		default:
			return nil, errors.New("unrecognized partition table at 0x8000")
		}
	}
	return nil, errors.New("missing partition table checksum")
}

// ESP images have a 24-byte header and a series of length-prefixed segments.
// The XOR checksum ends a 16-byte block. An optional digest covers that block too.
func validImage(img []byte) bool {
	if len(img) < 24 || img[0] != 0xe9 || img[1] == 0 || img[1] > 16 || binary.LittleEndian.Uint16(img[12:]) != 9 || img[23] > 1 {
		return false
	}
	pos, sum := uint64(24), byte(0xef)
	for range img[1] {
		if pos+8 > uint64(len(img)) {
			return false
		}
		size := uint64(binary.LittleEndian.Uint32(img[pos+4:]))
		pos += 8
		if pos+size > uint64(len(img)) {
			return false
		}
		for _, value := range img[pos : pos+size] {
			sum ^= value
		}
		pos += size
	}
	pos |= 15
	if pos >= uint64(len(img)) || img[pos] != sum {
		return false
	}
	if img[23] == 0 {
		return true
	}
	pos++
	digest := sha256.Sum256(img[:pos])
	return pos+32 <= uint64(len(img)) && bytes.Equal(digest[:], img[pos:pos+32])
}
