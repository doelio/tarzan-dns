// Package update checks tarzandns.eu for a newer build and installs it.
//
// The manifest is a static file. Every artifact carries an Ed25519 signature
// made with a key that never leaves the release machine, so a tampered
// download or a compromised web host cannot push code to users.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	ManifestURL = "https://tarzandns.eu/releases/latest.json"
	host        = "tarzandns.eu"
	maxSize     = 120 << 20
)

// ErrManual means the update could not be put in place automatically (for
// example the app sits in a folder it may not write to) and the user should
// download it instead.
var ErrManual = errors.New("E_UPDATE_MANUAL")

type Artifact struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Sig    string `json:"sig"`
}

type Manifest struct {
	Version   string              `json:"version"`
	Artifacts map[string]Artifact `json:"artifacts"`
}

// Platform is the manifest key for this build. macOS ships one universal app.
func Platform() string {
	if runtime.GOOS == "darwin" {
		return "darwin"
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

// SignedMessage is what the release key signs for an artifact.
func SignedMessage(version, platform, sha string) []byte {
	return []byte(fmt.Sprintf("tarzanDNS %s %s %s", version, platform, strings.ToLower(sha)))
}

// Newer reports whether version a is higher than b (dotted numbers).
func Newer(a, b string) bool {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

var client = &http.Client{Timeout: 5 * time.Minute}

// Check fetches the manifest and returns the artifact for this platform if
// it is newer than current. A nil artifact means there is nothing to do.
func Check(ctx context.Context, manifestURL, current string) (string, *Artifact, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return "", nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("update manifest: HTTP %d", resp.StatusCode)
	}
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return "", nil, err
	}
	a, ok := m.Artifacts[Platform()]
	if !ok || !Newer(m.Version, current) {
		return m.Version, nil, nil
	}
	return m.Version, &a, nil
}

// Verify checks an artifact's signature against the release public key.
func Verify(pubKey, version, platform string, a Artifact) error {
	pub, err := base64.StdEncoding.DecodeString(pubKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("update: bad public key")
	}
	sig, err := base64.StdEncoding.DecodeString(a.Sig)
	if err != nil {
		return errors.New("update: bad signature encoding")
	}
	if !ed25519.Verify(pub, SignedMessage(version, platform, a.SHA256), sig) {
		return errors.New("update: signature does not match")
	}
	return nil
}

// Download verifies the signature, fetches the artifact into dir and checks
// its hash. It returns the path of the downloaded file.
func Download(ctx context.Context, pubKey, version string, a Artifact, dir string, anyHost bool) (string, error) {
	if err := Verify(pubKey, version, Platform(), a); err != nil {
		return "", err
	}
	u, err := url.Parse(a.URL)
	if err != nil {
		return "", err
	}
	if !anyHost && (u.Scheme != "https" || u.Hostname() != host) {
		return "", errors.New("update: unexpected download location")
	}
	if a.Size <= 0 || a.Size > maxSize {
		return "", errors.New("update: unreasonable size")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("update download: HTTP %d", resp.StatusCode)
	}
	f, err := os.CreateTemp(dir, "tarzan-update-*")
	if err != nil {
		return "", ErrManual
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, a.Size+1))
	f.Close()
	if err == nil && n != a.Size {
		err = errors.New("update: size does not match")
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != strings.ToLower(a.SHA256) {
		err = errors.New("update: hash does not match")
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
