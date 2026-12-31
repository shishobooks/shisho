//go:build pocketqemu

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return key
}

// Provision separate TLS and release identities in the synthetic VM. Only the TLS
// key enters the server fixture. No private key enters the emulated flash.
func labServer(t *testing.T, dir string, flash []byte) *ecdsa.PrivateKey {
	t.Helper()
	arch, err := exec.CommandContext(t.Context(), "docker", "image", "inspect", "--format", "{{.Architecture}}", emulator).Output()
	require.NoError(t, err)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(dir, "serve"), "./testdata/serve.go")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+strings.TrimSpace(string(arch)), "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	tlsKey := testKey(t)
	tlsPEM := labCertificate(t, tlsKey)
	private, err := x509.MarshalECPrivateKey(tlsKey)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tls.pem"), tlsPEM, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "key.pem"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: private}), 0600))
	sign := testKey(t)
	pub, err := x509.MarshalPKIXPublicKey(&sign.PublicKey)
	require.NoError(t, err)
	clear(flash[0xff0100:0xff0600])
	copy(flash[0xff0100:0xff0500], tlsPEM)
	copy(flash[0xff0500:0xff0600], pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))
	return sign
}

func labCertificate(t *testing.T, key *ecdsa.PrivateKey) []byte {
	t.Helper()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "update.test"},
		DNSNames: []string{"update.test"}, NotBefore: time.Unix(1700000000, 0), NotAfter: time.Unix(1900000000, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:        true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func release(t *testing.T, sign *ecdsa.PrivateKey, image []byte, fault string) []byte {
	t.Helper()
	return versionedRelease(t, sign, image, fault, 2)
}

func versionedRelease(t *testing.T, sign *ecdsa.PrivateKey, image []byte, fault string, version uint32) []byte {
	t.Helper()
	h := make([]byte, 128)
	copy(h, "A4PQ-117-v1")
	binary.LittleEndian.PutUint32(h[12:], version)
	binary.LittleEndian.PutUint32(h[16:], uint32(len(image)))
	if fault == "invalid-image" {
		image = bytes.Clone(image)
		image[len(image)-1] ^= 1
	}
	sum := sha256.Sum256(image)
	copy(h[20:], sum[:])
	switch fault {
	case "wrong-board":
		h[0] = 'X'
	case "replay":
		binary.LittleEndian.PutUint32(h[12:], 1)
	case "oversize":
		binary.LittleEndian.PutUint32(h[16:], trialEnd-trialStart)
	case "bad-signature":
		sign = testKey(t)
	}
	digest := sha256.Sum256(h[:52])
	sig, err := ecdsa.SignASN1(rand.Reader, sign, digest[:])
	require.NoError(t, err)
	h[52] = byte(len(sig))
	copy(h[53:], sig)
	payload := append(h, image...)
	if fault == "damaged" {
		payload[len(payload)-1] ^= 1
	}
	return payload
}

func exerciseHTTPS(t *testing.T, clean, app, next []byte) {
	t.Helper()
	dir := t.TempDir()
	start := bytes.Clone(clean)
	copy(start[trialStart:], app)
	copy(start[selector:], selection(2, valid))
	copy(start[trialEnd-sector:], localBanks(clean))
	sign := labServer(t, dir, start)
	for _, tc := range []struct{ name, want string }{
		{"success", "HTTPS selected"},
		{"bad-signature", "HTTPS signature rejected"},
		{"wrong-board", "HTTPS target rejected"},
		{"replay", "HTTPS target rejected"},
		{"oversize", "HTTPS target rejected"},
		{"damaged", "HTTPS digest rejected"},
		{"invalid-image", "HTTPS image rejected"},
		{"redirect", "HTTPS response rejected"},
		{"truncated", "HTTPS transfer failed"},
		{"untrusted", "HTTPS connection failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flash := bytes.Clone(start)
			if tc.name == "untrusted" {
				clear(flash[0xff0100:0xff0500])
				copy(flash[0xff0100:], labCertificate(t, testKey(t)))
			}
			require.NoError(t, os.WriteFile(filepath.Join(dir, "release.bin"), release(t, sign, next, tc.name), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "fault"), []byte(tc.name), 0600))
			after, uart, _ := runVM(t, flash, "", dir)
			require.Contains(t, uart, tc.want)
			require.True(t, bytes.Equal(flash[:0xe000], after[:0xe000]))
			require.True(t, bytes.Equal(flash[selector:stockStart], after[selector:stockStart]))
			require.True(t, bytes.Equal(flash[trialStart:], after[trialStart:]))
			switch tc.name {
			case "success":
				require.True(t, bytes.Equal(next, after[stockStart:stockStart+len(next)]))
				require.True(t, bytes.Equal(selection(3, fresh), after[0xe000:selector]))
				clear(after[0xff0000:0xff0020])
				copy(after[0xff0000:], "SHISHO-QEMU-ota-confirm")
				_, log, _ := emulate(t, after, "")
				require.Contains(t, log, "LAB running=10000")
				require.Contains(t, log, "LAB confirmed")
			case "damaged", "truncated", "invalid-image":
				require.Equal(t, sector, bytes.Count(after[0xe000:selector], []byte{255}))
			default:
				require.True(t, bytes.Equal(flash, after), "rejected before first erase")
			}
		})
	}
}

// A separate opt-in fixture for the RAM-only USB probe. The signing key
// stays in this process. The hardware receives a public key and test data.
func TestUSBReleaseFixture(t *testing.T) {
	t.Parallel()
	dir := os.Getenv("SHISHO_A4_USB_FIXTURE")
	if dir == "" {
		t.Skip("no output directory requested")
	}
	sign := testKey(t)
	pub, err := x509.MarshalPKIXPublicKey(&sign.PublicKey)
	require.NoError(t, err)
	packet := make([]byte, 256)
	copy(packet, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))
	image := readPrivate(t, "../../../tmp/pocket/a4/native/update/build/a4-lab.bin")
	require.True(t, validImage(image))
	packet = append(packet, release(t, sign, image, "bad-signature")[:128]...)
	packet = append(packet, release(t, sign, image, "damaged")...)
	packet = append(packet, release(t, sign, image, "success")...)
	f, err := os.OpenFile(filepath.Join(dir, "cases.bin"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	_, err = f.Write(packet)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

// Keep the entire flash from each boot, including the bootloader's decisions.
// No host changes to either slot or selector between the two downloads.
func exerciseCycle(t *testing.T, clean []byte) {
	t.Helper()
	const dirImages = "../../../tmp/pocket/a4/native/https/build/"
	flash := bytes.Clone(clean)
	copy(flash[trialStart:], readPrivate(t, dirImages+"a4-lab.bin"))
	copy(flash[trialEnd-sector:], localBanks(clean))
	copy(flash[selector:], selection(2, fresh))
	dir := t.TempDir()
	sign := labServer(t, dir, flash)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fault"), []byte("success"), 0600))
	for _, v := range []uint32{2, 3} {
		image := readPrivate(t, dirImages+"stage"+strconv.Itoa(int(v))+".bin")
		require.True(t, validImage(image))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "release.bin"), versionedRelease(t, sign, image, "success", v), 0600))
		after, uart, _ := runVM(t, flash, "", dir)
		require.Contains(t, uart, "HTTPS confirmed")
		require.Contains(t, uart, "HTTPS selected")
		at, other, record := stockStart, trialStart, 0xe000
		if v == 3 {
			at, other, record = trialStart, stockStart, selector
		}
		require.True(t, bytes.Equal(selection(v+1, fresh), after[record:record+sector]))
		require.True(t, bytes.Equal(image, after[at:at+len(image)]))
		require.True(t, bytes.Equal(localBanks(clean), after[at+0x500000-sector:at+0x500000-sector+700]))
		require.True(t, bytes.Equal(flash[other:other+0x500000], after[other:other+0x500000]))
		require.True(t, bytes.Equal(flash[:0xe000], after[:0xe000]))
		require.True(t, bytes.Equal(flash[trialEnd:], after[trialEnd:]))
		flash = after
	}
	failed, log, _ := emulate(t, flash, "")
	require.Contains(t, log, "HTTPS deliberately unconfirmed")
	require.True(t, bytes.Equal(selection(4, pending), failed[selector:stockStart]))
	returned, log, _ := emulate(t, failed, "")
	require.Contains(t, log, "HTTPS returned v2")
	require.True(t, bytes.Equal(selection(4, aborted), returned[selector:stockStart]))
	require.True(t, bytes.Equal(selection(3, valid), returned[0xe000:selector]))
	require.True(t, bytes.Equal(flash[stockStart:], returned[stockStart:]))
	require.NoError(t, recoverStock(clean, returned, memoryWriter(returned)))
	restored := boot(t, returned, true, ^uint32(0))
	require.True(t, bytes.Equal(restored[:trialStart], clean[:trialStart]))
}
