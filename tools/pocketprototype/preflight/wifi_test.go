//go:build pocketqemu

package main

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWiFiOrigin(t *testing.T) {
	t.Parallel()
	image := bytes.Repeat([]byte{11}, 12000)
	server := newWiFiOrigin(t, netip.MustParseAddr("127.0.0.1"), image)
	checkOrigin(t, server, image, nil)
}

func TestUpgradeOrigin(t *testing.T) {
	t.Parallel()
	first, second := []byte("second version"), []byte("third version")
	server := newWiFiOrigin(t, netip.MustParseAddr("127.0.0.1"), first, second)
	checkOrigin(t, server, first, second)
}

func checkOrigin(t *testing.T, server *wifiOrigin, image, second []byte) {
	t.Helper()
	require.Len(t, server.config, 1320)
	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(bytes.TrimRight(server.config[6:1030], "\x00")))
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{ServerName: "update.test", RootCAs: roots, MinVersion: tls.VersionTLS12, Time: func() time.Time { return time.Unix(1800000000, 0) }}}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	get := func(token string, code int) []byte {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.url, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, code, resp.StatusCode)
		b, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return b
	}
	get("wrong", http.StatusForbidden)
	token := string(server.config[1286:1318])
	if second != nil {
		for i, expected := range [][]byte{image, second} {
			packet := get(token, 200)
			require.Equal(t, expected, packet[128:])
			require.Equal(t, uint32(i+2), binary.LittleEndian.Uint32(packet[12:]))
		}
		get(token, http.StatusGone)
		return
	}
	require.Equal(t, image, get(token, 200)[128:])
	require.NotEqual(t, image, get(token, 200)[128:])
	require.Equal(t, image, get(token, 200)[128:])
	get(token, http.StatusGone)
}

type wifiOrigin struct {
	config []byte
	url    string
	done   chan struct{}
}

// Serve only the authorized sequence of test releases. The client gets
// this fixed-width binary configuration separately from the LAN credentials.
func newWiFiOrigin(t *testing.T, ip netip.Addr, image []byte, upgrade ...[]byte) *wifiOrigin {
	t.Helper()
	require.True(t, ip.Is4() && (ip.IsPrivate() || ip.IsLoopback()))
	listener, err := net.ListenTCP("tcp4", net.TCPAddrFromAddrPort(netip.AddrPortFrom(ip, 0)))
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	key := testKey(t)
	cert := labCertificate(t, key)
	tlsCert, _ := pem.Decode(cert)
	sign := testKey(t)
	der, err := x509.MarshalPKIXPublicKey(&sign.PublicKey)
	require.NoError(t, err)
	pub := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	var nonce [16]byte
	_, err = rand.Read(nonce[:])
	require.NoError(t, err)
	token := hex.EncodeToString(nonce[:])
	cfg := make([]byte, 1320)
	copy(cfg, ip.AsSlice())
	binary.LittleEndian.PutUint16(cfg[4:], listener.Addr().(*net.TCPAddr).AddrPort().Port())
	require.Less(t, len(cert), 1024)
	require.Less(t, len(pub), 256)
	copy(cfg[6:], cert)
	copy(cfg[1030:], pub)
	copy(cfg[1286:], token)
	packets := [][]byte{release(t, sign, image, "bad-signature"), release(t, sign, image, "damaged"), release(t, sign, image, "success")}
	if len(upgrade) > 0 {
		require.Len(t, upgrade, 1)
		packets = [][]byte{release(t, sign, image, "success"), versionedRelease(t, sign, upgrade[0], "success", 3)}
	}
	var requests atomic.Uint32
	done := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /update", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		n := requests.Add(1)
		if int(n) > len(packets) {
			w.WriteHeader(http.StatusGone)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(packets[n-1])))
		_, _ = w.Write(packets[n-1])
		if int(n) == len(packets) {
			close(done)
		}
	})
	srv := http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second, TLSConfig: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{tlsCert.Bytes}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}}
	go func() { _ = srv.ServeTLS(listener, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })
	return &wifiOrigin{config: cfg, url: "https://" + listener.Addr().String() + "/update", done: done}
}

func TestWiFiTrial(t *testing.T) {
	t.Parallel()
	serveTrial(t, false)
}

func TestLiveTrial(t *testing.T) {
	t.Parallel()
	serveTrial(t, true)
}

func serveTrial(t *testing.T, live bool) {
	t.Helper()
	if live && os.Getenv("SHISHO_A4_LIVE") != "1" {
		t.Skip("requires an explicit two-slot test")
	}
	host := os.Getenv("SHISHO_A4_WIFI_BIND")
	config := os.Getenv("SHISHO_A4_WIFI_CONFIG")
	if host == "" || config == "" {
		t.Skip("requires an explicit private LAN address and temporary config file")
	}
	ip, err := netip.ParseAddr(host)
	require.NoError(t, err)
	require.True(t, ip.IsPrivate())
	const base = "../../../tmp/pocket/a4/native/"
	imagePath := base + "update/build/a4-lab.bin"
	var upgrade [][]byte
	if live {
		imagePath = base + "live/build/stage2.bin"
		third := readPrivate(t, base+"live/build/stage3.bin")
		require.True(t, validImage(third))
		require.Equal(t, []byte{'3', 0}, third[48:50])
		upgrade = append(upgrade, third)
	}
	image := readPrivate(t, imagePath)
	require.True(t, validImage(image))
	require.Equal(t, []byte{'2', 0}, image[48:50])
	server := newWiFiOrigin(t, ip, image, upgrade...)
	out, err := os.OpenFile(config, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Remove(config) })
	_, err = out.Write(server.config)
	require.NoError(t, err)
	require.NoError(t, out.Close())
	select {
	case <-server.done:
		time.Sleep(time.Second)
	case <-time.After(4 * time.Minute):
		t.Fatal("Wi-Fi trial expired")
	}
}
