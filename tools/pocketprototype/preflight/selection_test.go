package main

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStockSelection(t *testing.T) {
	t.Parallel()
	d := bytes.Repeat([]byte{0xff}, 8192)
	copy(d, selection(1, valid))
	require.Equal(t, uint32(0x4743989a), binary.LittleEndian.Uint32(d[28:]))
	require.NoError(t, stockSelected(d))
	for i := range 32 {
		partial := bytes.Clone(d)
		copy(partial[4096:], selection(2, fresh)[:i])
		if i > 0 {
			require.Error(t, stockSelected(partial))
		}
		require.False(t, selectsTrial(partial))
	}
	copy(d[4096:], selection(2, fresh))
	require.True(t, selectsTrial(d))
	for _, state := range []uint32{pending, aborted, invalid, valid, 0xffffffff} {
		copy(d[4096:], selection(2, state))
		require.False(t, selectsTrial(d))
		require.Error(t, stockSelected(d))
	}
	copy(d[sector:], bytes.Repeat([]byte{255}, sector))
	for _, i := range []int{0, 24, 28, 512, 8191} {
		bad := bytes.Clone(d)
		bad[i] ^= 1
		require.Error(t, stockSelected(bad))
	}
	require.Error(t, stockSelected(d[:4096]))
}

func selectsTrial(data []byte) bool {
	return len(data) == 2*sector && bytes.Equal(data[:sector], selection(1, valid)) && bytes.Equal(data[sector:], selection(2, fresh))
}
