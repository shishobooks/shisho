package main

import (
	"bytes"
	"fmt"

	"github.com/pkg/errors"
)

const (
	stockStart = 0x10000
	trialStart = 0x510000
	trialEnd   = 0xa10000
	selector   = 0xf000
)

// Model recovery while held in ROM download mode. The caller has already
// authenticated the backup pair and board. A writer must refresh the live
// snapshot from readback. Never restore user data or erase the second app.
func recoverStock(backup, live []byte, write func(int, []byte) error) error {
	if len(backup) != flashSize || len(live) != flashSize || !bytes.Equal(backup[:0x9000], live[:0x9000]) {
		return errors.New("recovery requires a matching bootloader and partition table")
	}
	parts, err := inspect(backup)
	if err != nil {
		return err
	}
	first, second, metadata := false, false, false
	for _, p := range parts {
		if p.kind == 1 && p.subtype == 0 {
			if metadata || p.start != 0xe000 || p.end != stockStart {
				return errors.New("unexpected boot record layout")
			}
			metadata = true
		}
		if p.kind != 0 {
			continue
		}
		if p.subtype == 0x10 && p.start == stockStart && p.end == trialStart && p.validApp {
			first = true
		}
		if p.subtype == 0x11 && p.start == trialStart && p.end == trialEnd {
			second = true
		}
	}
	if !first || !second || !metadata {
		return errors.New("unrecognized recovery layout")
	}
	if err := stockSelected(backup[0xe000:stockStart]); err != nil {
		return err
	}
	restore := func(start, end int) error {
		for at := start; at < end; at += sector {
			want := backup[at : at+sector]
			if bytes.Equal(want, live[at:at+sector]) {
				continue
			}
			if err := write(at, bytes.Clone(want)); err != nil {
				return fmt.Errorf("recovery at %#x: %w", at, err)
			}
			if !bytes.Equal(want, live[at:at+sector]) {
				return errors.Errorf("recovery readback mismatch at %#x", at)
			}
		}
		return nil
	}
	if err := restore(stockStart, trialStart); err != nil {
		return err
	}
	if !bytes.Equal(backup[stockStart:trialStart], live[stockStart:trialStart]) {
		return errors.New("stock verification failed")
	}
	return restore(0xe000, stockStart)
}

// Rehearse on a private copy. Only the first app and two selector sectors
// can differ. The original snapshot remains usable for another rehearsal.
func rehearseStock(backup, snapshot []byte) (int, error) {
	live := bytes.Clone(snapshot)
	count := 0
	err := recoverStock(backup, live, func(at int, data []byte) error {
		if at < 0xe000 || at+len(data) > trialStart || len(data) != sector || at%sector != 0 {
			return errors.New("outside recovery region")
		}
		count++
		copy(live[at:], data)
		return nil
	})
	if err != nil {
		return 0, err
	}
	if !bytes.Equal(live[0xe000:trialStart], backup[0xe000:trialStart]) ||
		!bytes.Equal(live[:0xe000], snapshot[:0xe000]) || !bytes.Equal(live[trialStart:], snapshot[trialStart:]) {
		return 0, errors.New("rehearsal comparison failed")
	}
	return count, nil
}
