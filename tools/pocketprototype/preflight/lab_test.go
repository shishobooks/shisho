//go:build pocketqemu

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const emulator = "espressif/idf:v5.5.5@sha256:a9231d0697ab8f7517cc072e93b7c83e04907bfbfba80b6440d7dbbf90665cf2"

func readPrivate(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func emulate(t *testing.T, flash []byte, stopAt string) (after []byte, uart string, trace []byte) {
	t.Helper()
	return runVM(t, flash, stopAt, t.TempDir())
}

func runVM(t *testing.T, flash []byte, stopAt, dir string) (after []byte, uart string, trace []byte) {
	t.Helper()
	path := filepath.Join(dir, "lab.bin")
	require.NoError(t, os.WriteFile(path, flash, 0600))
	ctx, cancel := context.WithTimeout(t.Context(), 105*time.Second)
	defer cancel()
	// Single-threaded TCG avoids intermittent SMP emulator crashes during
	// flash writes. Stop at entry for images without lab UART output.
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network=none", "--cpus=2", "-v", dir+":/lab", "-e", "STOP_AT="+stopAt, "--entrypoint", "bash", emulator, "-ec", `
 cd /tmp
 cp /lab/lab.bin .
 timing=()
 limit=320
 if [[ -f /lab/serve ]]; then
   cp /lab/serve .
   ./serve >origin.log 2>&1 &
   timing=(-nic user,model=open_eth)
   limit=850
 elif [[ -z "$STOP_AT" ]]; then
   timing=(-icount 3)
 fi
 /opt/esp/tools/qemu-xtensa/*/qemu/bin/qemu-system-xtensa -machine esp32s3 -accel tcg,thread=single "${timing[@]}" -nographic -no-reboot \
   -drive file=lab.bin,if=mtd,format=raw -d in_asm -D trace >uart 2>&1 &
 pid=$!
 for ((i=0; i<limit; ++i)); do
   kill -0 "$pid" 2>/dev/null || break
   grep -q "Returned from app_main" uart && break
   if [[ -n "$STOP_AT" ]] && grep -Fq "$STOP_AT" trace; then break; fi
   sleep 0.1
 done
 kill -TERM "$pid" 2>/dev/null || true
 wait "$pid" || test $? = 143
 if [[ -s origin.log ]]; then tail -4 origin.log >>uart; fi
 cp uart trace lab.bin /lab/
 `)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	uart = string(readPrivate(t, filepath.Join(dir, "uart")))
	trace = readPrivate(t, filepath.Join(dir, "trace"))
	after = readPrivate(t, path)
	require.Len(t, after, flashSize)
	return after, uart, trace
}

// Mount only a disposable flash file. The original backup, NVS, filesystem,
// fonts, crash dumps, USB and the network stay outside the emulator.
func boot(t *testing.T, flash []byte, expectStock bool, state uint32, markers ...string) []byte {
	t.Helper()
	entry := func(base int) string {
		pc := binary.LittleEndian.Uint32(flash[base+4:])
		return fmt.Sprintf("0x%08x:  entry", pc)
	}
	var stopAt string
	if expectStock {
		stopAt = entry(stockStart)
	} else if len(markers) == 0 {
		stopAt = entry(trialStart)
	}
	after, uart, trace := emulate(t, flash, stopAt)
	entered := func(base int) bool {
		return bytes.Contains(trace, []byte("\n"+entry(base)))
	}
	require.Equal(t, expectStock, entered(stockStart), "stock entry")
	require.Equal(t, !expectStock, entered(trialStart), "trial entry")
	for _, marker := range markers {
		require.Contains(t, uart, marker)
	}
	if expectStock {
		require.NotContains(t, uart, "LAB running=510000")
	}
	require.True(t, bytes.Equal(after[:selector], flash[:selector]), "modified bootloader, table, NVS or stock selector")
	require.True(t, bytes.Equal(after[stockStart:trialEnd], flash[stockStart:trialEnd]), "modified an application slot")
	if state == ^uint32(0) {
		require.True(t, bytes.Equal(after[selector:stockStart], flash[selector:stockStart]), "unexpected selection change")
	} else {
		require.True(t, bytes.Equal(selection(2, state), after[selector:stockStart]), "second selector state %d, wanted %d", binary.LittleEndian.Uint32(after[selector+24:]), state)
	}
	t.Logf("stock entry=%t second selector=%d markers=%v", expectStock, binary.LittleEndian.Uint32(after[selector+24:]), markers)
	return after
}

func TestA4Boot(t *testing.T) {
	t.Parallel()
	root := os.Getenv("SHISHO_A4_BACKUP")
	require.NotEmpty(t, root)
	first, second := filepath.Join(root, "first.bin"), filepath.Join(root, "second.bin")
	const project = "../../../tmp/pocket/a4/native/project/build/"
	const app = project + "a4-lab.bin"
	r, err := verify(first, second, project+"partition_table/partition-table.bin", app)
	require.NoError(t, err)
	source := readPrivate(t, first)
	require.Equal(t, r.hash, sha256.Sum256(source))
	require.NoError(t, stockSelected(source[0xe000:stockStart]))
	require.Equal(t, "ecb38b259f762bf94d7b4150eb65955af5ae6598ea0bd5f8c996e114c4551cea", fmt.Sprintf("%x", sha256.Sum256(source[:tableStart])))
	require.Equal(t, "9274db3effd0373a674c6f4ffc1385cf4017e2e4551c5ee9880bc5f9f6eb946c", fmt.Sprintf("%x", sha256.Sum256(source[stockStart:trialStart])))
	image := readPrivate(t, app)
	trial := readPrivate(t, "../../../tmp/pocket/a4/native/trial/build/a4-lab.bin")
	require.False(t, bytes.Equal(image, trial))
	clean := bytes.Repeat([]byte{0xff}, flashSize)
	copy(clean[:0x9000], source[:0x9000])
	copy(clean[0xe000:trialEnd], source[0xe000:trialEnd])
	staged := bytes.Clone(clean)
	copy(staged[trialStart:], image)
	copy(staged[selector:], selection(2, fresh))
	require.True(t, selectsTrial(staged[0xe000:stockStart]))

	t.Run("both-unbootable", func(t *testing.T) {
		damaged := bytes.Clone(clean)
		clear(damaged[stockStart:trialStart])
		copy(damaged[trialStart:], image[:len(image)/2])
		copy(damaged[selector:], selection(2, valid))
		require.False(t, validImage(damaged[stockStart:trialStart]))
		require.False(t, validImage(damaged[trialStart:trialEnd]))
		require.NoError(t, recoverStock(clean, damaged, memoryWriter(damaged)))
		boot(t, damaged, true, ^uint32(0))
	})
	t.Run("cycle", func(t *testing.T) {
		exerciseCycle(t, clean)
	})
	for _, mode := range []string{"panel", "live", "wifi", "trial"} {
		t.Run(mode+"-probe", func(t *testing.T) {
			dir := "../../../tmp/pocket/a4/native/" + mode + "/build/"
			probeImage := readPrivate(t, dir+"a4-lab.bin")
			require.NoError(t, compareSlot(source, r.partitions, readPrivate(t, dir+"partition_table/partition-table.bin"), probeImage))
			probe := bytes.Clone(clean)
			copy(probe[trialStart:], probeImage)
			if mode == "live" {
				copy(probe[trialEnd-sector:], localBanks(clean))
			}
			copy(probe[selector:], selection(2, fresh))
			boot(t, boot(t, probe, false, pending), true, aborted)
		})
	}
	t.Run("https", func(t *testing.T) {
		const lab = "../../../tmp/pocket/a4/native/https/build/"
		client := readPrivate(t, lab+"a4-lab.bin")
		require.NoError(t, compareSlot(source, r.partitions, readPrivate(t, lab+"partition_table/partition-table.bin"), client))
		exerciseHTTPS(t, clean, client, readPrivate(t, "../../../tmp/pocket/a4/native/update/build/a4-lab.bin"))
	})
	t.Run("ota", func(t *testing.T) {
		const update = "../../../tmp/pocket/a4/native/update/build/"
		next := readPrivate(t, update+"a4-lab.bin")
		require.NoError(t, compareSlot(source, r.partitions, readPrivate(t, update+"partition_table/partition-table.bin"), next))
		require.False(t, bytes.Equal(image, next))
		exerciseOTA(t, clean, staged, image, next)
	})
	t.Run("unconfirmed", func(t *testing.T) {
		next := boot(t, staged, false, pending, "LAB state=1", "LAB banks=700 panel=UC8279C")
		boot(t, next, true, aborted)
	})
	t.Run("bad-bank", func(t *testing.T) {
		bad := bytes.Clone(staged)
		bad[stockStart+0x1b9774] ^= 1
		boot(t, bad, false, pending, "LAB refused display")
	})
	t.Run("confirmed", func(t *testing.T) {
		confirmed := bytes.Clone(staged)
		copy(confirmed[0xff0000:], "SHISHO-QEMU-confirm")
		next := boot(t, confirmed, false, valid, "LAB state=1", "LAB confirmed")
		next = boot(t, next, false, valid, "LAB state=2", "LAB banks=700")
		copy(next[0xff0000:], "SHISHO-QEMU-return")
		next = boot(t, next, false, invalid, "LAB returning")
		next = boot(t, next, true, invalid)
		clear(next[trialStart : trialStart+len(image)])
		copy(next[selector:stockStart], clean[selector:stockStart])
		copy(next[0xff0000:], clean[0xff0000:])
		require.True(t, bytes.Equal(clean, next), "reversal did not reproduce the initial sanitized image")
		boot(t, next, true, ^uint32(0))
	})
	t.Run("usb-replacement", func(t *testing.T) {
		// Legacy USB replacement while the stock image is still intact.
		old := bytes.Clone(clean)
		copy(old[trialStart:], trial)
		copy(old[selector:], selection(2, valid))
		old = boot(t, old, false, valid)
		copy(old[selector:stockStart], clean[selector:stockStart])
		old = boot(t, old, true, ^uint32(0))
		for i := trialStart; i < trialStart+sector; i++ {
			old[i] = 0xff
		}
		old = boot(t, old, true, ^uint32(0))
		for i := trialStart; i < trialStart+max(len(image), len(trial)); i++ {
			old[i] = 0xff
		}
		copy(old[trialStart:], image)
		require.True(t, bytes.Equal(old[trialStart:trialStart+len(image)], image))
		copy(old[selector:], selection(2, fresh))
		copy(old[0xff0000:], "SHISHO-QEMU-confirm")
		boot(t, old, false, valid, "LAB confirmed")
	})
	t.Run("interrupted", func(t *testing.T) {
		partial := bytes.Clone(clean)
		copy(partial[trialStart:], image[:len(image)/2])
		boot(t, partial, true, ^uint32(0))
		partial = bytes.Clone(staged)
		partial[selector+31] = 0xff
		boot(t, partial, true, ^uint32(0))
	})
}

// A simulated download in the disposable VM feeds the real IDF OTA APIs.
// None of the user's data partitions or network credentials are present.
func exerciseOTA(t *testing.T, clean, staged, previous, image []byte) {
	t.Helper()
	flash := bytes.Clone(staged)
	copy(flash[selector:], selection(2, valid))
	payloadSize := max(len(image), len(previous))
	require.LessOrEqual(t, payloadSize, trialEnd-trialStart-sector)
	copy(flash[trialEnd:], image)
	// First installation provisions the inactive slot's final sector on
	// this device, while the original application is still available.
	banks := localBanks(staged)
	copy(flash[trialEnd-sector:], banks)
	command := func(action string, running int, markers ...string) {
		t.Helper()
		clear(flash[0xff0000:0xff0020])
		copy(flash[0xff0000:], "SHISHO-QEMU-ota-"+action)
		binary.LittleEndian.PutUint32(flash[0xff0020:], uint32(len(image)))
		after, uart, _ := emulate(t, flash, "")
		require.True(t, bytes.Equal(after[:0xe000], flash[:0xe000]))
		require.True(t, bytes.Equal(after[trialEnd:], flash[trialEnd:]))
		end := running + 0x500000
		require.True(t, bytes.Equal(after[running:end], flash[running:end]), "active slot was modified")
		require.Contains(t, uart, fmt.Sprintf("LAB running=%x", running))
		for _, m := range markers {
			require.Contains(t, uart, m)
		}
		t.Logf("%s running=%#x %v", action, running, markers)
		flash = after
	}
	command("check", trialStart, "LAB banks=700")
	flash[trialEnd-sector] ^= 1
	command("install", trialStart, "LAB refused display")
	require.True(t, bytes.Equal(clean[stockStart:trialStart], flash[stockStart:trialStart]))
	flash[trialEnd-sector] ^= 1
	command("install", trialStart, "LAB staged=1")
	require.True(t, bytes.Equal(image, flash[stockStart:stockStart+len(image)]))
	require.True(t, bytes.Equal(banks, flash[trialStart-sector:trialStart-sector+len(banks)]))
	command("confirm", stockStart, "LAB state=1", "LAB banks=700", "LAB confirmed")
	// Offer the other build to exercise the reverse direction as well.
	image = previous
	copy(flash[trialEnd:], image)
	beforeCut := bytes.Clone(flash[0xe000:selector])
	command("cut", stockStart, "LAB transfer interrupted", "LAB staged=0")
	// esp_ota_begin clears the inactive record as soon as staging
	// starts. Only the confirmed slot must still be selectable.
	require.True(t, bytes.Equal(beforeCut, flash[0xe000:selector]))
	require.Equal(t, sector, bytes.Count(flash[selector:stockStart], []byte{0xff}))
	require.False(t, validImage(flash[trialStart:trialEnd]))
	command("install", stockStart, "LAB state=2", "LAB staged=1")
	command("check", trialStart, "LAB state=1", "LAB banks=700")
	command("check", stockStart, "LAB state=2", "LAB banks=700")
	command("install", stockStart, "LAB staged=1")
	command("confirm", trialStart, "LAB state=1", "LAB confirmed")
	command("check", trialStart, "LAB state=2", "LAB banks=700")
	require.True(t, bytes.Equal(image, flash[trialStart:trialStart+len(image)]))

	// Rehearse USB recovery. Rebuild stock before changing its selection,
	// then prove stock boots before removing the last working reader.
	require.NoError(t, recoverStock(clean, flash, memoryWriter(flash)))
	flash = boot(t, flash, true, ^uint32(0))
	copy(flash[trialStart:trialEnd], clean[trialStart:trialEnd])
	copy(flash[trialEnd:trialEnd+payloadSize], clean[trialEnd:trialEnd+payloadSize])
	copy(flash[0xff0000:0xff0024], clean[0xff0000:0xff0024])
	require.True(t, bytes.Equal(clean, flash), "stock recovery changed unrelated sectors")
}

func localBanks(staged []byte) []byte {
	banks := bytes.Clone(staged[0x1c9bf4 : 0x1c9bf4+245])
	banks = append(banks, staged[0x1c9ee8:0x1c9ee8+245]...)
	banks = append(banks, staged[0x1c9774:0x1c9774+210]...)
	return banks
}

func memoryWriter(flash []byte) func(int, []byte) error {
	return func(at int, data []byte) error {
		copy(flash[at:], data)
		return nil
	}
}
