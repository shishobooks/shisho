package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pkg/errors"
)

const apiURL = "https://api.appstoreconnect.apple.com"

// client talks to the App Store Connect API.
type client struct {
	url             string
	key             *ecdsa.PrivateKey
	keyID, issuerID string
	http            *http.Client
}

// newClient reads the API key the environment names, as `mise ios:upload`
// does. Without a path, it's the key's file in the folder Apple's tools look
// in.
func newClient() (*client, error) {
	c := &client{
		url: apiURL, keyID: os.Getenv("APP_STORE_CONNECT_KEY_ID"), issuerID: os.Getenv("APP_STORE_CONNECT_ISSUER_ID"),
		http: &http.Client{Timeout: time.Minute},
	}
	if c.keyID == "" || c.issuerID == "" {
		return nil, errors.New("set APP_STORE_CONNECT_KEY_ID and APP_STORE_CONNECT_ISSUER_ID")
	}
	path := os.Getenv("APP_STORE_CONNECT_KEY_PATH")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, errors.WithStack(err)
		}
		path = filepath.Join(home, ".appstoreconnect", "private_keys", "AuthKey_"+c.keyID+".p8")
	}
	data, err := os.ReadFile(path) //nolint:gosec // The maintainer's own key.
	if err != nil {
		return nil, errors.WithStack(err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.Errorf("%s isn't a .p8 key", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.Wrap(err, path)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.Errorf("%s isn't an App Store Connect key", path)
	}
	c.key = key
	return c, nil
}

// token signs a token for one request. Apple accepts none that lasts over 20
// minutes.
func (c *client) token() (string, error) {
	now := time.Now()
	t := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"iss": c.issuerID, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "aud": "appstoreconnect-v1",
	})
	t.Header["kid"] = c.keyID
	signed, err := t.SignedString(c.key)
	return signed, errors.WithStack(err)
}

// resource is a JSON:API resource.
type resource struct {
	Type          string                  `json:"type"`
	ID            string                  `json:"id,omitempty"`
	Attributes    map[string]any          `json:"attributes,omitempty"`
	Relationships map[string]relationship `json:"relationships,omitempty"`
}

type relationship struct {
	Data any `json:"data,omitempty"`
}

func (r resource) attr(name string) string {
	s, _ := r.Attributes[name].(string)
	return s
}

// related is the id of the resource a relationship is to, when the request
// included it.
func (r resource) related(name string) string {
	data, _ := r.Relationships[name].Data.(map[string]any)
	id, _ := data["id"].(string)
	return id
}

// to is a relationship to one resource.
func to(kind, id string) relationship {
	return relationship{Data: map[string]string{"type": kind, "id": id}}
}

// get reads one resource, or nil when there's none.
func (c *client) get(ctx context.Context, path string) (*resource, error) {
	var out struct {
		Data *resource `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// list reads every page of a list.
func (c *client) list(ctx context.Context, path string) ([]resource, error) {
	var all []resource
	for path != "" {
		data, next, err := c.page(ctx, path)
		if err != nil {
			return nil, err
		}
		all = append(all, data...)
		path = next
	}
	return all, nil
}

// page reads one page of a list, and the path of the next, if any.
func (c *client) page(ctx context.Context, path string) (data []resource, next string, err error) {
	var out struct {
		Data  []resource `json:"data"`
		Links struct {
			Next string `json:"next"`
		} `json:"links"`
	}
	err = c.do(ctx, http.MethodGet, path, nil, &out)
	return out.Data, strings.TrimPrefix(out.Links.Next, c.url), err
}

func (c *client) create(ctx context.Context, r resource) (*resource, error) {
	var out struct {
		Data *resource `json:"data"`
	}
	err := c.do(ctx, http.MethodPost, "/v1/"+r.Type, map[string]any{"data": r}, &out)
	return out.Data, err
}

func (c *client) update(ctx context.Context, r resource) error {
	return c.do(ctx, http.MethodPatch, "/v1/"+r.Type+"/"+r.ID, map[string]any{"data": r}, nil)
}

func (c *client) delete(ctx context.Context, kind, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/"+kind+"/"+id, nil, nil)
}

func (c *client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return errors.WithStack(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.url+path, reader)
	if err != nil {
		return errors.WithStack(err)
	}
	token, err := c.token()
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.WithStack(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return errors.WithStack(err)
	}
	if resp.StatusCode >= 300 {
		return errors.Errorf("%s %s: %s", method, path, apiError(resp.Status, data))
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return errors.WithStack(json.Unmarshal(data, out))
}

// apiError is what Apple says is wrong, which names the field or the missing
// piece of the listing. A refused submission lists those under its meta.
func apiError(status string, body []byte) string {
	type detail struct {
		Title  string `json:"title"`
		Detail string `json:"detail"`
	}
	var parsed struct {
		Errors []struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
			Meta   struct {
				Associated map[string][]detail `json:"associatedErrors"`
			} `json:"meta"`
		} `json:"errors"`
	}
	if json.Unmarshal(body, &parsed) != nil || len(parsed.Errors) == 0 {
		return status
	}
	lines := []string{status}
	for _, e := range parsed.Errors {
		lines = append(lines, "  "+e.Title+": "+e.Detail)
		for _, details := range e.Meta.Associated {
			for _, d := range details {
				lines = append(lines, "    "+d.Title+": "+d.Detail)
			}
		}
	}
	return strings.Join(lines, "\n")
}
