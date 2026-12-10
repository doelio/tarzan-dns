// Command release signs builds and writes the update manifest.
//
//	go run ./cmd/release keygen
//	go run ./cmd/release manifest -version 0.2.0 -base https://tarzandns.eu/download \
//	    -out site/public/releases/latest.json darwin=path/to/mac.zip windows-amd64=path/to.exe
//
// The private key lives in ~/.config/tarzandns-release/ed25519.key, outside
// the repository. Whoever holds it can ship code to every installed copy.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tarzandns/internal/update"
)

func keyPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "tarzandns-release", "ed25519.key")
}

func die(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 2 {
		die("usage: release keygen | manifest ...")
	}
	switch os.Args[1] {
	case "keygen":
		if _, err := os.Stat(keyPath()); err == nil {
			die("a key already exists at %s; refusing to overwrite it", keyPath())
		}
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		os.MkdirAll(filepath.Dir(keyPath()), 0o700)
		if err := os.WriteFile(keyPath(), []byte(base64.StdEncoding.EncodeToString(priv)), 0o600); err != nil {
			die("%v", err)
		}
		fmt.Println(base64.StdEncoding.EncodeToString(pub))
	case "pubkey":
		fmt.Println(base64.StdEncoding.EncodeToString(loadKey().Public().(ed25519.PublicKey)))
	case "manifest":
		fs := flag.NewFlagSet("manifest", flag.ExitOnError)
		version := fs.String("version", "", "version being released")
		base := fs.String("base", "https://tarzandns.eu/download", "URL prefix the files are served under")
		out := fs.String("out", "", "manifest file to write")
		fs.Parse(os.Args[2:])
		if *version == "" || *out == "" || fs.NArg() == 0 {
			die("manifest needs -version, -out and at least one platform=file")
		}
		priv := loadKey()
		m := update.Manifest{Version: *version, Artifacts: map[string]update.Artifact{}}
		for _, arg := range fs.Args() {
			platform, file, ok := strings.Cut(arg, "=")
			if !ok {
				die("expected platform=file, got %q", arg)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				die("%v", err)
			}
			sum := sha256.Sum256(data)
			sha := hex.EncodeToString(sum[:])
			m.Artifacts[platform] = update.Artifact{
				URL:    *base + "/" + filepath.Base(file),
				SHA256: sha,
				Size:   int64(len(data)),
				Sig:    base64.StdEncoding.EncodeToString(ed25519.Sign(priv, update.SignedMessage(*version, platform, sha))),
			}
		}
		data, _ := json.MarshalIndent(m, "", "  ")
		os.MkdirAll(filepath.Dir(*out), 0o755)
		if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
			die("%v", err)
		}
		fmt.Printf("wrote %s for %s (%d artifacts)\n", *out, *version, len(m.Artifacts))
	default:
		die("unknown command %q", os.Args[1])
	}
}

func loadKey() ed25519.PrivateKey {
	raw, err := os.ReadFile(keyPath())
	if err != nil {
		die("no release key at %s (run: go run ./cmd/release keygen)", keyPath())
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != ed25519.PrivateKeySize {
		die("release key at %s is not valid", keyPath())
	}
	return ed25519.PrivateKey(key)
}
