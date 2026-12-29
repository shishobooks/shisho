package main

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pkg/errors"
)

const (
	apiURL = "https://androidpublisher.googleapis.com"
	scope  = "https://www.googleapis.com/auth/androidpublisher"
)

// serviceAccount is the fields of a service account's JSON key that signing
// in needs.
type serviceAccount struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

// client talks to the Google Play Developer API as a service account.
type client struct {
	api     string
	http    *http.Client
	account serviceAccount
	key     *rsa.PrivateKey
	token   string
}

// newClient reads a service account's JSON key, as Google Cloud's console
// downloads it.
func newClient(path string) (*client, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The maintainer's own key.
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var account serviceAccount
	if err := json.Unmarshal(data, &account); err != nil {
		return nil, errors.Wrapf(err, "%s isn't a service account's JSON key", path)
	}
	if account.ClientEmail == "" || account.PrivateKey == "" || account.TokenURI == "" {
		return nil, errors.Errorf("%s isn't a service account's JSON key", path)
	}
	block, _ := pem.Decode([]byte(account.PrivateKey))
	if block == nil {
		return nil, errors.Errorf("%s has no private key", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.Wrap(err, path)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.Errorf("%s's private key isn't RSA", path)
	}
	// Long enough for a large bundle on a slow connection.
	return &client{api: apiURL, http: &http.Client{Timeout: 20 * time.Minute}, account: account, key: key}, nil
}

// signIn trades a signed assertion for an access token, which lasts an
// hour, longer than an upload takes.
func (c *client) signIn(ctx context.Context) error {
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": c.account.ClientEmail, "scope": scope, "aud": c.account.TokenURI,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}).SignedString(c.key)
	if err != nil {
		return errors.WithStack(err)
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.account.TokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return errors.WithStack(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := c.send(req, &out); err != nil {
		return errors.Wrap(err, "signing in as "+c.account.ClientEmail)
	}
	if out.AccessToken == "" {
		return errors.New("Google gave no access token")
	}
	c.token = out.AccessToken
	return nil
}

// call sends JSON, or nothing, to the API and reads JSON back.
func (c *client) call(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return errors.WithStack(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.api+path, reader)
	if err != nil {
		return errors.WithStack(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.authorized(req, out)
}

// postFile sends a file's bytes to the API and reads JSON back. It knows the
// file's length and how to open it again, so the transport can send it
// again after a dropped connection.
func (c *client) postFile(ctx context.Context, path, file string, out any) error {
	info, err := os.Stat(file)
	if err != nil {
		return errors.WithStack(err)
	}
	open := func() (io.ReadCloser, error) { return os.Open(file) } //nolint:gosec // The bundle mise built.
	body, err := open()
	if err != nil {
		return errors.WithStack(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.api+path, body)
	if err != nil {
		_ = body.Close()
		return errors.WithStack(err)
	}
	req.ContentLength = info.Size()
	req.GetBody = open
	req.Header.Set("Content-Type", "application/octet-stream")
	return c.authorized(req, out)
}

func (c *client) authorized(req *http.Request, out any) error {
	req.Header.Set("Authorization", "Bearer "+c.token)
	return errors.Wrap(c.send(req, out), req.Method+" "+req.URL.Path)
}

func (c *client) send(req *http.Request, out any) error {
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
		return errors.WithStack(&statusError{code: resp.StatusCode, message: apiError(resp.Status, data)})
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return errors.WithStack(json.Unmarshal(data, out))
}

// statusError is a response Google refused, with what it says is wrong.
type statusError struct {
	code    int
	message string
}

func (e *statusError) Error() string { return e.message }

// apiError is what Google says is wrong, with the reasons its details
// carry, such as CHANGES_ALREADY_IN_REVIEW. The API and the token endpoint
// word their errors differently.
func apiError(status string, body []byte) string {
	var parsed struct {
		Error any `json:"error"`
		// The token endpoint's.
		Description string `json:"error_description"`
	}
	if json.Unmarshal(body, &parsed) != nil {
		return status
	}
	switch e := parsed.Error.(type) {
	case map[string]any:
		parts := []string{status}
		if message, _ := e["message"].(string); message != "" {
			parts[0] += ": " + message
		}
		details, _ := e["details"].([]any)
		for _, d := range details {
			detail, _ := d.(map[string]any)
			if reason, _ := detail["reason"].(string); reason != "" {
				parts = append(parts, "("+reason+")")
			}
		}
		return strings.Join(parts, " ")
	case string:
		if parsed.Description != "" {
			return status + ": " + e + ": " + parsed.Description
		}
		return status + ": " + e
	}
	return status
}
