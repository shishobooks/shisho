//go:build pocketassets

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// Scan the actual program bytes as well as the linker's symbols. Keep all
// third-party data in the pinned SDK outside this repository.
func TestDiagnosticAssets(t *testing.T) {
	t.Parallel()
	const base = "../../tmp/pocket/"
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(base + path)
		require.NoError(t, err)
		return b
	}
	display := read("sdk/libs/display/FreeInkDisplay/src/lut/Uc8279cA4Luts.h")
	battery := read("sdk/libs/hardware/BatteryMonitor/src/BatteryMonitor.cpp")
	touch := read("sdk/libs/hardware/InputManager/src/gsl/EegoA4GslFirmware.h")
	path := os.Getenv("SHISHO_A4_IMAGE")
	if path == "" {
		path = base + "a4/build/shisho-a4.bin"
	}
	image, err := os.ReadFile(path)
	require.NoError(t, err)
	var included []string
	checkTable := func(src []byte, name string, size int) {
		t.Helper()
		data := sourceTable(t, src, name, size)
		if bytes.Contains(image, data) {
			included = append(included, name)
		}
	}
	for _, variant := range []string{"", "FAST_"} {
		for reg := 20; reg <= 24; reg++ {
			checkTable(display, fmt.Sprintf("A4_UC8279C_%sLUT_%d", variant, reg), 49)
		}
	}
	checkTable(display, "A4_UC8279C_GRAY_LUT", 210)
	checkTable(display, "A4_UC8279C_GRAY3_TRANSITION_LUT", 70)
	checkTable(battery, "CW2015_BATINFO", 64)
	checkTable(touch, "EEGO_A4_GSL_FIRMWARE", 36696)
	// This is an inventory of the local build, not a redistribution grant.
	t.Logf("Stock display records in local diagnostic: %v", included)
	if os.Getenv("SHISHO_A4_LOCAL_TABLES") == "1" {
		require.Empty(t, included, "on-device display data must stay out of this image")
		return
	}
	require.NotContains(t, included, "CW2015_BATINFO")
	require.NotContains(t, included, "EEGO_A4_GSL_FIRMWARE")
	require.Len(t, included, 12, "review the diagnostic inventory if the display driver changes")
}

// The pinned headers use hexadecimal values. The refresh registers omit
// trailing zeros. Each touchscreen entry occupies two 32-bit words on S3.
func sourceTable(t *testing.T, src []byte, name string, size int) []byte {
	t.Helper()
	decl := regexp.MustCompile("(?s)\\b" + name + `\[[^=;]+?=\s*\{(.*?)\};`)
	match := decl.FindSubmatch(src)
	require.Len(t, match, 2, name)
	body := regexp.MustCompile(`//[^\n]*`).ReplaceAll(match[1], nil)
	var data []byte
	for _, token := range regexp.MustCompile(`0x[0-9a-fA-F]+`).FindAll(body, -1) {
		if name == "EEGO_A4_GSL_FIRMWARE" {
			word, err := strconv.ParseUint(string(token), 0, 32)
			require.NoError(t, err)
			data = binary.LittleEndian.AppendUint32(data, uint32(word))
		} else {
			b, err := strconv.ParseUint(string(token), 0, 8)
			require.NoError(t, err)
			data = append(data, byte(b))
		}
	}
	if size == 49 {
		require.Contains(t, []int{7, 15}, len(data))
		data = append(data, make([]byte, size-len(data))...)
	}
	require.Len(t, data, size, name)
	if name == "EEGO_A4_GSL_FIRMWARE" {
		require.Equal(t, "076ac8cb283d055660f79f7ea0e10a33533563065d6866c095ad3e74537f3051", fmt.Sprintf("%x", sha256.Sum256(data)))
	}
	return data
}
