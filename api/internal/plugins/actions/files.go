package actions

// Uploads and downloads (Epic 62 story 62.02 §1, README §5.3).
//
// A form's file field sends its file first: POST /api/plugins/{id}/uploads, multipart, one
// file of at most 8 MiB, text/csv. It is kept under <data>/plugins/uploads/<id>/<upload_id>
// for 10 minutes, for that person's next action of that plugin only, which reads it once
// (the file goes as it is read). An op that makes a file registers it and answers its URL,
// /api/plugins/{id}/downloads/{token}: a token of 256 random bits held here, bound to the
// person and the plugin, valid 5 minutes, served once.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/Hamza-Labs-Core/Maktaba/api/internal/plugins/hostops"
)

// Limits of the files.
const (
	MaxUpload   = 8 << 20
	UploadTTL   = 10 * time.Minute
	DownloadTTL = 5 * time.Minute
	// MaxDownload is the largest file an op may register.
	MaxDownload = 64 << 20
)

var idRe = regexp.MustCompile(`^[0-9a-f]{32,64}$`)

func randomID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

type upload struct {
	user, plugin, path string
	expires            time.Time
}

type download struct {
	user, plugin, name, contentType string
	body                            []byte
	expires                         time.Time
}

// files holds the uploads and downloads of one door.
type files struct {
	mu        sync.Mutex
	uploads   map[string]upload
	downloads map[string]download
}

func newFiles() *files {
	return &files{uploads: map[string]upload{}, downloads: map[string]download{}}
}

// sweep drops what has expired (files on disk too). Called with mu held.
func (f *files) sweep(now time.Time) {
	for id, u := range f.uploads {
		if now.After(u.expires) {
			_ = os.Remove(u.path)
			delete(f.uploads, id)
		}
	}
	for t, d := range f.downloads {
		if now.After(d.expires) {
			delete(f.downloads, t)
		}
	}
}

// keep stores an uploaded file under dir and answers its id.
func (f *files) keep(dir, user, plugin string, body []byte, now time.Time) (string, error) {
	if dir == "" {
		return "", errors.New("actions: no data directory for uploads")
	}
	id := randomID(16)
	folder := filepath.Join(dir, "plugins", "uploads", plugin)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(folder, id)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sweep(now)
	f.uploads[id] = upload{user: user, plugin: plugin, path: path, expires: now.Add(UploadTTL)}
	return id, nil
}

// take reads an upload once: the person's and the plugin's, not expired. It goes as it is
// read, whatever the action then does.
func (f *files) take(id, user, plugin string, now time.Time) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sweep(now)
	u, ok := f.uploads[id]
	if !ok || u.user != user || u.plugin != plugin {
		return nil, hostops.ErrUpload
	}
	delete(f.uploads, id)
	b, err := os.ReadFile(u.path)
	_ = os.Remove(u.path)
	if err != nil {
		return nil, hostops.ErrUpload
	}
	return b, nil
}

// offer registers a file an op made and answers its token.
func (f *files) offer(user, plugin, name, contentType string, body []byte, now time.Time) (string, error) {
	if len(body) > MaxDownload {
		return "", errors.New("actions: a download is larger than 64 MiB")
	}
	t := randomID(32)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sweep(now)
	f.downloads[t] = download{user: user, plugin: plugin, name: name, contentType: contentType, body: body,
		expires: now.Add(DownloadTTL)}
	return t, nil
}

// fetch serves a download once: the person's and the plugin's, not expired.
func (f *files) fetch(token, user, plugin string, now time.Time) (download, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sweep(now)
	d, ok := f.downloads[token]
	if !ok || d.user != user || d.plugin != plugin {
		return download{}, false
	}
	delete(f.downloads, token)
	return d, true
}
