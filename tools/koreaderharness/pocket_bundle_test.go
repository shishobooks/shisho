//go:build koreaderharness && pocket

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/httputil"
)

// This local experiment binds a selection to one existing Device. No server
// routes or extra passwords are required in a real Shisho installation.
type resourceFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"sha256"`
}

type resourceClient struct {
	client               *http.Client
	username, credential string
}

const maxAsset = 512 << 20

var (
	assetName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,80}\.(ttf|ifo|idx|dict|dict\.dz)$`)
	errAsset  = errors.New("invalid resource or digest")
)

func metadata(path string) (resourceFile, error) {
	var result resourceFile
	info, err := os.Lstat(path)
	if err != nil {
		return result, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxAsset {
		return result, errAsset
	}
	f, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxAsset+1))
	if err != nil {
		return result, err
	}
	if n != info.Size() {
		return result, errAsset
	}
	return resourceFile{filepath.Base(path), n, hex.EncodeToString(h.Sum(nil))}, nil
}

func resourceBundle(service *devices.Service, id, root string, names []string) (http.Handler, error) {
	allowed := map[string]bool{}
	files := make([]resourceFile, 0, len(names))
	for _, name := range names {
		if !assetName.MatchString(name) || allowed[name] {
			return nil, errAsset
		}
		item, err := metadata(filepath.Join(root, name))
		if err != nil {
			return nil, err
		}
		files = append(files, item)
		allowed[name] = true
	}
	e := echo.New()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, key, ok := r.BasicAuth()
		device, err := service.GetByCredential(r.Context(), key)
		if !ok || err != nil || device == nil || device.ID != id {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		user, err := service.AuthenticateOwner(r.Context(), device)
		if err != nil || user.Username != name {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/manifest" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(files)
			return
		}
		file := r.URL.Path[1:]
		if !allowed[file] {
			http.NotFound(w, r)
			return
		}
		if err := httputil.ServeFile(e.NewContext(r, w), filepath.Join(root, file), errAsset); err != nil {
			http.Error(w, "Unavailable", http.StatusNotFound)
		}
	}), nil
}

func (c resourceClient) fetch(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.username, c.credential)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%w: HTTP %d", errAsset, resp.StatusCode)
	}
	return resp.Body, nil
}

func (c resourceClient) copyFile(ctx context.Context, base, dir string, item resourceFile) error {
	in, err := c.fetch(ctx, base+"/"+item.Name)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(filepath.Join(dir, item.Name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(in, item.Size+1))
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if n != item.Size || hex.EncodeToString(h.Sum(nil)) != item.Digest {
		return errAsset
	}
	return nil
}

func (c resourceClient) install(ctx context.Context, base, root string) error {
	in, err := c.fetch(ctx, base+"/manifest")
	if err != nil {
		return err
	}
	defer in.Close()
	var files []resourceFile
	data, err := io.ReadAll(io.LimitReader(in, 65537))
	if err != nil {
		return err
	}
	if len(data) > 65536 || json.Unmarshal(data, &files) != nil || len(files) == 0 || len(files) > 32 {
		return errAsset
	}
	dir, err := os.MkdirTemp(root, "bundle-")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	current := filepath.Join(root, "current")
	changed := false
	have := map[string]bool{}
	for _, item := range files {
		if !assetName.MatchString(item.Name) || have[item.Name] || item.Size <= 0 || item.Size > maxAsset {
			return errAsset
		}
		have[item.Name] = true
		path := filepath.Join(current, item.Name)
		if existing, readErr := metadata(path); readErr == nil && existing == item {
			if err = os.Link(path, filepath.Join(dir, item.Name)); err != nil {
				return err
			}
			continue
		}
		changed = true
		if err = c.copyFile(ctx, base, dir, item); err != nil {
			return err
		}
	}
	if !changed {
		entries, readErr := os.ReadDir(current)
		if readErr == nil && len(entries) == len(files) {
			return nil
		}
	}
	link := filepath.Join(dir, "activate")
	if err = os.Symlink(filepath.Base(dir), link); err != nil {
		return err
	}
	if err = os.Rename(link, current); err != nil {
		return err
	}
	keep = true
	return nil
}
