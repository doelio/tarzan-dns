package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{{"0.2.0", "0.1.9", true}, {"0.10.0", "0.9.0", true}, {"1.0", "1.0.0", false}, {"0.1.0", "0.2.0", false}, {"v1.2.1", "1.2", true}}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q,%q) = %v", c.a, c.b, got)
		}
	}
}

// serve returns a manifest server for one artifact signed with a fresh key.
func serve(t *testing.T, version string, body []byte, tamper func(*Artifact)) (string, string) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sum := sha256.Sum256(body)
	sha := hex.EncodeToString(sum[:])
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	a := Artifact{URL: srv.URL + "/file", SHA256: sha, Size: int64(len(body)),
		Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, SignedMessage(version, Platform(), sha)))}
	if tamper != nil {
		tamper(&a)
	}
	mux.HandleFunc("/latest.json", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(Manifest{Version: version, Artifacts: map[string]Artifact{Platform(): a}})
	})
	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) { w.Write(body) })
	return srv.URL + "/latest.json", base64.StdEncoding.EncodeToString(pub)
}

func TestCheckAndDownload(t *testing.T) {
	body := []byte("new build")
	url, pub := serve(t, "0.3.0", body, nil)

	if v, a, err := Check(t.Context(), url, "0.3.0"); err != nil || a != nil || v != "0.3.0" {
		t.Fatalf("same version: got artifact %v, err %v", a, err)
	}
	_, a, err := Check(t.Context(), url, "0.2.0")
	if err != nil || a == nil {
		t.Fatalf("older version: artifact %v, err %v", a, err)
	}
	path, err := Download(t.Context(), pub, "0.3.0", *a, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(body) {
		t.Errorf("downloaded %q", got)
	}
	// The production path refuses any host but tarzandns.eu.
	if _, err := Download(t.Context(), pub, "0.3.0", *a, t.TempDir(), false); err == nil {
		t.Error("download from a foreign host was accepted")
	}
}

func TestDownloadRejectsTampering(t *testing.T) {
	body := []byte("new build")
	cases := map[string]func(*Artifact){
		"wrong hash": func(a *Artifact) { a.SHA256 = hex.EncodeToString(make([]byte, 32)) },
		"wrong sig":  func(a *Artifact) { a.Sig = base64.StdEncoding.EncodeToString(make([]byte, 64)) },
		"wrong size": func(a *Artifact) { a.Size++ },
	}
	for name, tamper := range cases {
		url, pub := serve(t, "0.3.0", body, tamper)
		_, a, err := Check(t.Context(), url, "0.2.0")
		if err != nil || a == nil {
			t.Fatalf("%s: check failed: %v", name, err)
		}
		if _, err := Download(t.Context(), pub, "0.3.0", *a, t.TempDir(), true); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A valid signature for another version must not carry over.
	url, pub := serve(t, "0.3.0", body, nil)
	_, a, _ := Check(t.Context(), url, "0.2.0")
	if _, err := Download(t.Context(), pub, "0.4.0", *a, t.TempDir(), true); err == nil {
		t.Error("signature for 0.3.0 accepted as 0.4.0")
	}
	// A different key must not verify.
	_, otherPub := serve(t, "0.3.0", body, nil)
	if _, err := Download(t.Context(), otherPub, "0.3.0", *a, t.TempDir(), true); err == nil {
		t.Error("artifact accepted under the wrong key")
	}
}
