//go:build koreaderharness && pocketfirmware

package main

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/stretchr/testify/require"
)

// Each host build runs its upstream KOSync client. OPDS discovery and
// document identification are independent host-side checks.
func TestPocketFirmware(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	var previous func(string, string)
	for _, name := range []string{"CrossPoint", "CrossInk"} {
		dev, err := s.devices.Create(s.ctx, s.user.ID, name, devices.DeviceTypeKOReader)
		require.NoError(t, err)
		target, err := findAcquisition(s.ctx, s.url, s.user.Username, dev.Credential, "Long Book")
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		require.NoError(t, err)
		req.SetBasicAuth(s.user.Username, dev.Credential)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		path := filepath.Join(t.TempDir(), "book.epub")
		require.NoError(t, downloadFirmwareBook(path, resp.Body))
		doc, err := fingerprint.ComputeKOReaderPartialMD5(path)
		require.NoError(t, err)
		position := "/body/DocFragment[4]/body/p[3]/text().12"
		if name == "CrossInk" {
			position = "/body/DocFragment[6]/body/p[7]/text().9"
		}
		launch := func(op, want string) {
			t.Helper()
			cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/sources/"+name)
			key := fmt.Sprintf("%x", md5.Sum([]byte(dev.Credential)))
			basic := base64.StdEncoding.EncodeToString([]byte(s.user.Username + ":" + dev.Credential))
			cmd.Stdin = strings.NewReader(strings.Join([]string{s.url + "/koreader", s.user.Username, dev.Credential, key, basic, doc, op, position}, "\n") + "\n")
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", out)
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			if op == "push" {
				require.Len(t, lines, 2)
				var payload map[string]any
				require.NoError(t, json.Unmarshal([]byte(lines[0]), &payload))
				require.Len(t, payload, 5)
				for _, field := range []string{"document", "progress", "percentage", "device", "device_id"} {
					require.Contains(t, payload, field)
				}
			}
			require.Equal(t, want, lines[len(lines)-1])
		}
		if name == "CrossInk" {
			launch("pull", "/body/DocFragment[4]/body/p[3]/text().12")
		}
		launch("push", position)
		if previous != nil {
			previous("pull", position)
		}
		previous = launch
		t.Logf("%s authenticated, pushed and retrieved a position for the OPDS copy", name)
	}
}

func downloadFirmwareBook(path string, r io.Reader) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}
