package main

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func recoveryFixture(t *testing.T) []byte {
	t.Helper()
	clean := testFlash()
	// Use the backed-up A4 layout, including the empty zero-filled second slot.
	first := clean[tableStart : tableStart+32]
	second := clean[tableStart+32 : tableStart+64]
	first[9], first[10] = 0, 0x50
	second[6], second[9], second[10] = 0x51, 0, 0x50
	checksumTable(clean)
	clear(clean[trialStart:trialEnd])
	copy(clean[0xe000:], selection(1, valid))
	// Even an intact pair of apps cannot identify a safe boot record location.
	require.Error(t, recoverStock(clean, bytes.Clone(clean), nil))
	copy(clean[0x8060:0x8080], clean[0x8040:0x8060])
	meta := clean[0x8040:0x8060]
	clear(meta)
	meta[0], meta[1], meta[2] = 0xaa, 0x50, 1
	binary.LittleEndian.PutUint32(meta[4:], 0xe000)
	binary.LittleEndian.PutUint32(meta[8:], 2*sector)
	check := md5.Sum(clean[tableStart:0x8060])
	copy(clean[0x8070:], check[:])

	return clean
}

func TestRestoreUnbootable(t *testing.T) {
	t.Parallel()
	clean := recoveryFixture(t)
	live := bytes.Clone(clean)
	clear(live[stockStart:trialStart])
	live[trialStart] = 4
	live[0x9000] = 12
	live[trialEnd] = 15
	copy(live[selector:], selection(2, valid))
	corrupted := bytes.Clone(live)
	var writes []int
	write := func(at int, sectorData []byte) error {
		writes = append(writes, at)
		if len(sectorData) != sector {
			return errors.New("expected one full sector")
		}
		copy(live[at:], sectorData)
		return nil
	}
	for _, index := range []int{0, tableStart} {
		live[index] ^= 1
		require.Error(t, recoverStock(clean, live, write))
		live[index] ^= 1
	}
	require.Empty(t, writes)
	// A bad readback and a disconnected write must both leave the selector alone.
	require.Error(t, recoverStock(clean, live, func(int, []byte) error { return nil }))
	calls := 0
	require.Error(t, recoverStock(clean, live, func(at int, data []byte) error {
		calls++
		if calls == 3 {
			return errors.New("device disconnected")
		}
		return write(at, data)
	}))
	require.Equal(t, 3, calls)
	require.True(t, bytes.Equal(corrupted[0xe000:stockStart], live[0xe000:stockStart]))
	require.NoError(t, recoverStock(clean, live, write))
	require.Equal(t, selector, writes[len(writes)-1])
	require.True(t, bytes.Equal(live[0xe000:trialStart], clean[0xe000:trialStart]))
	require.True(t, bytes.Equal(live[trialStart:], corrupted[trialStart:]))
	require.True(t, bytes.Equal(live[:0xe000], corrupted[:0xe000]))
	writes = nil
	require.NoError(t, recoverStock(clean, live, write))
	require.Empty(t, writes)
}

func TestOfflineRecovery(t *testing.T) {
	t.Parallel()
	backup := recoveryFixture(t)
	live := bytes.Clone(backup)
	clear(live[stockStart : stockStart+sector])
	copy(live[selector:], selection(2, valid))
	live[0x9000] = 22
	live[trialEnd] = 18
	original := bytes.Clone(live)
	count, err := rehearseStock(backup, live)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	require.True(t, bytes.Equal(original, live))
	count, err = rehearseStock(backup, backup)
	require.NoError(t, err)
	require.Zero(t, count)
}
