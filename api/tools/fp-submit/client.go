package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const submissionsPath = "/v1/releases/submissions"

// state is a submission as the store tells it (store/web/releases.ts).
type state struct {
	ID            string   `json:"id"`
	Status        string   `json:"status"`
	ReviewReasons []string `json:"review_reasons"`
	Reasons       []string `json:"reasons"`
	// Upload is there while the store waits for the files: two URLs, each good for an hour.
	// They are secrets: nothing here prints them.
	Upload *struct {
		Package string `json:"package"`
		Source  string `json:"source"`
	} `json:"upload"`
}

// refusal is the store's own "no": asking again changes nothing.
type refusal struct {
	status int
	code   string
}

func (r *refusal) Error() string {
	words := map[string]string{
		"developer_key_inactive": "the store does not know this key, or it is revoked: register its public half on the tv.maktaba account",
		"not_maktaba_publisher":  "this key's account is not the tv.maktaba publisher",
		"submissions_closed":     "the store takes no submissions now",
		"agreement_required":     "the tv.maktaba account must accept the current developer agreement",
		"version_exists":         "the store has this version with another package; a version is never replaced",
	}
	if r.code == "" {
		return fmt.Sprintf("the store answered HTTP %d", r.status)
	}
	if w := words[r.code]; w != "" {
		return r.code + ": " + w
	}
	return fmt.Sprintf("%s (HTTP %d)", r.code, r.status)
}

type client struct {
	base *url.URL
	key  developerKey
	http *http.Client
	// pause waits between two tries (the tests').
	pause func(context.Context, time.Duration) error
}

func newClient(store string, key developerKey) (*client, error) {
	u, err := url.Parse(strings.TrimSuffix(store, "/"))
	if err != nil {
		return nil, err
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
	if u.Host == "" || u.Path != "" || (u.Scheme != "https" && (u.Scheme != "http" || !local)) {
		return nil, fmt.Errorf("-store is not an https origin: %s", store)
	}
	return &client{base: u, key: key, pause: pause, http: &http.Client{
		Timeout: 10 * time.Minute, // a 50 MB package on a slow line
		// a signed request is for one host and path: it never follows a redirect
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func pause(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// authorization signs one request. The store takes it for 5 minutes and once.
func (c *client) authorization(method, path string, body []byte, at time.Time, nonce string) string {
	sum := sha256.Sum256(body)
	msg := fmt.Sprintf("MKS-Developer\n%s\n%s\n%s\n%d\n%s\n%x", c.base.Host, method, path, at.Unix(), nonce, sum)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(c.key.priv, []byte(msg)))
	return fmt.Sprintf("MKS-Developer key=%s, ts=%d, nonce=%s, sig=%s", c.key.id, at.Unix(), nonce, sig)
}

// tries is how often a request is made when the store cannot be reached, is busy or fails.
const tries = 5

// again runs f until it answers something other than a fault of the line or the server.
func (c *client) again(ctx context.Context, f func() error) error {
	var err error
	for i := range tries {
		if i > 0 {
			if e := c.pause(ctx, time.Duration(1<<i)*2*time.Second); e != nil {
				return e
			}
		}
		err = f()
		var r *refusal
		if err == nil || (errors.As(err, &r) && r.status < 500 && r.status != http.StatusTooManyRequests) {
			return err
		}
	}
	return err
}

// send makes one signed request. Making it again is safe: the store answers a repeated start
// or upload notice with the submission as it is.
func (c *client) send(ctx context.Context, method, path string, body []byte) (state, error) {
	var st state
	err := c.again(ctx, func() error {
		req, err := http.NewRequestWithContext(ctx, method, c.base.String()+path, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", c.authorization(method, path, body, time.Now(), rand.Text()))
		req.Header.Set("User-Agent", "maktaba-release")
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := c.http.Do(req)
		if err != nil {
			return bare(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
			var e struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(raw, &e)
			return &refusal{status: res.StatusCode, code: e.Error}
		}
		st = state{}
		if err := json.Unmarshal(raw, &st); err != nil || st.Status == "" {
			return fmt.Errorf("the store's answer is not a submission")
		}
		return nil
	})
	return st, err
}

// bare takes the URL out of a request's error: an upload's URL is a secret.
func bare(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

// put uploads one file to its URL.
func (c *client) put(ctx context.Context, to string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, to, bytes.NewReader(data))
	if err != nil {
		return errors.New("the store's upload address is not a URL")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return bare(err)
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("the upload answered HTTP %d", res.StatusCode)
	}
	return nil
}

// submit takes one package through the store and answers where it is after its checks, or
// after wait.
func (c *client) submit(ctx context.Context, p pack, wait, every time.Duration) (state, error) {
	en, ar := notes(p.version)
	body, err := json.Marshal(map[string]any{
		"plugin_id": p.id, "version": p.version, "package_sha256": p.sha256(),
		"package_size": len(p.data), "source_size": len(p.source), "notes_en": en, "notes_ar": ar,
	})
	if err != nil {
		return state{}, err
	}
	var st state
	// an upload that fails starts over: the store answers with fresh URLs
	for i := range 3 {
		if i > 0 {
			if e := c.pause(ctx, time.Duration(i)*5*time.Second); e != nil {
				return st, e
			}
		}
		if st, err = c.send(ctx, http.MethodPost, submissionsPath, body); err != nil {
			return st, err
		}
		if st.Status != "uploading" {
			break // an earlier run got this far
		}
		if st.Upload == nil || st.ID == "" {
			return st, errors.New("the store gave no upload address")
		}
		if err = c.put(ctx, st.Upload.Package, p.data); err != nil {
			continue
		}
		if err = c.put(ctx, st.Upload.Source, p.source); err != nil {
			continue
		}
		st, err = c.send(ctx, http.MethodPost, submissionsPath+"/"+url.PathEscape(st.ID)+"/uploaded", nil)
		break
	}
	if err != nil {
		return st, err
	}
	for end := time.Now().Add(wait); st.Status == "checking" && time.Now().Before(end); {
		if err := c.pause(ctx, every); err != nil {
			return st, err
		}
		if st, err = c.send(ctx, http.MethodGet, submissionsPath+"/"+url.PathEscape(st.ID), nil); err != nil {
			return st, err
		}
	}
	return st, nil
}
