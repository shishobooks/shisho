//go:build koreaderharness && pocket

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/stretchr/testify/require"
)

// A test-only resource surface uses the same Shisho Device as OPDS.
func TestPocketResources(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	auth := resourceClient{username: s.user.Username, credential: s.device.Credential}
	_, err := findAcquisition(s.ctx, s.url, auth.username, auth.credential, "Long Book")
	require.NoError(t, err)
	src := t.TempDir()
	root := t.TempDir()
	font, err := os.ReadFile("../../tmp/pocket/sdk/libs/book/FreeInkBook/test/fixtures/fonts/DejaVuSans.ttf")
	require.NoError(t, err)
	write := func(name string, data []byte) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(src, name), data, 0600))
	}
	write("regular.ttf", font)
	write("private.txt", []byte("unrelated file"))
	write("local.ifo", []byte("StarDict's dict ifo file\nversion=2.4.2\nbookname=Train\nwordcount=1\nidxfilesize=14\nsametypesequence=m\n"))
	build := func(value string) http.Handler {
		t.Helper()
		index := binary.BigEndian.AppendUint32([]byte("clock\x00"), 0)
		write("local.idx", binary.BigEndian.AppendUint32(index, uint32(len(value))))
		write("local.dict", []byte(value))
		handler, err := resourceBundle(s.devices, s.device.ID, src, []string{"regular.ttf", "local.ifo", "local.idx", "local.dict"})
		require.NoError(t, err)
		return handler
	}
	serve := func(h http.Handler) string {
		t.Helper()
		server := httptest.NewServer(h)
		t.Cleanup(server.Close)
		return server.URL
	}
	first := serve(build("First definition"))
	link := &pocketLink{}
	auth.client = &http.Client{Transport: link}
	install := func(url string) error { return auth.install(t.Context(), url, root) }
	other, err := s.devices.Create(s.ctx, s.user.ID, "Other", devices.DeviceTypeKOReader)
	require.NoError(t, err)
	auth.credential = other.Credential
	require.ErrorContains(t, install(first), "403")
	auth.credential = s.device.Credential
	require.NoError(t, install(first))
	open := func(want string) {
		t.Helper()
		base := filepath.Join(root, "current")
		cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--headless", "--state", root, "--font", filepath.Join(base, "regular.ttf"), "--dictionary", filepath.Join(base, "local.ifo"))
		cmd.Stdin = strings.NewReader("dictionary clock\n")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%.200s", out)
		var got struct{ Definition string }
		require.NoError(t, json.NewDecoder(bytes.NewReader(out)).Decode(&got))
		require.Equal(t, want, got.Definition)
		require.NoFileExists(t, filepath.Join(base, "private.txt"))
	}
	open("First definition")
	before, err := os.Readlink(filepath.Join(root, "current"))
	require.NoError(t, err)
	require.NoError(t, install(first))
	after, err := os.Readlink(filepath.Join(root, "current"))
	require.NoError(t, err)
	require.Equal(t, before, after)
	next := serve(build(strings.Repeat("New definition. ", 20)))
	link.cutDownload = true
	require.Error(t, install(next))
	link.cutDownload = false
	open("First definition")
	write("local.dict", bytes.Repeat([]byte("x"), 320))
	require.Error(t, install(next))
	open("First definition")
	final := serve(build("Updated definition"))
	require.NoError(t, install(final))
	open("Updated definition")
	for _, name := range []string{"../font.ttf", "private.txt", "../local.idx"} {
		_, err = resourceBundle(s.devices, s.device.ID, src, []string{name})
		require.Error(t, err)
	}
	require.NoError(t, s.devices.Delete(s.ctx, s.user.ID, s.device.ID))
	require.ErrorContains(t, install(final), "403")
	open("Updated definition")
}
