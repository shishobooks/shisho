package main

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStreamVerifier(t *testing.T) {
	t.Parallel()
	packet := bytes.Repeat([]byte{23}, 256+3*128+2*2050)
	binary.LittleEndian.PutUint32(packet[256+128+16:], 2050)
	binary.LittleEndian.PutUint32(packet[256+256+2050+16:], 2050)
	const prompts = "SIGNED key\r\nSIGNED header 0\nSIGNED signature rejected\nSIGNED header 1\nSIGNED data 0 2048\nSIGNED data 2048 2\nSIGNED bytes=2050 verified=0 ms=4 heap=400\nSIGNED header 2\nSIGNED data 0 2048\nSIGNED data 2048 2\nSIGNED bytes=2050 verified=1 ms=4 heap=400\nSIGNED result=1\n"
	var out bytes.Buffer
	require.NoError(t, streamVerifier(strings.NewReader(prompts), &out, packet))
	require.Equal(t, packet, out.Bytes())
	for _, bad := range []string{"", strings.Replace(prompts, "data 0", "data 1", 1), strings.Replace(prompts, "verified=0", "verified=1", 1), strings.Replace(prompts, "result=1", "result=0", 1)} {
		out.Reset()
		require.Error(t, streamVerifier(strings.NewReader(bad), &out, packet))
	}
	require.Error(t, streamVerifier(strings.NewReader(prompts), &out, packet[:len(packet)-1]))
}
