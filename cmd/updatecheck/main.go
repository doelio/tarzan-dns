// Command updatecheck does what an installed copy does when it updates:
// reads the live manifest, verifies the signature, downloads the build for
// this platform and checks its hash. It installs nothing.
//
//	go run ./cmd/updatecheck            # as if running version 0.0.0
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"tarzandns/internal/update"
)

func main() {
	current := "0.0.0"
	if len(os.Args) > 1 {
		current = os.Args[1]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	v, art, err := update.Check(ctx, update.ManifestURL, current)
	if err != nil {
		fmt.Println("check failed:", err)
		os.Exit(1)
	}
	if art == nil {
		fmt.Printf("latest is %s; nothing newer than %s for %s\n", v, current, update.Platform())
		return
	}
	dir, _ := os.MkdirTemp("", "updatecheck")
	defer os.RemoveAll(dir)
	file, err := update.Download(ctx, update.PublicKey, v, *art, dir, false)
	if err != nil {
		fmt.Println("download failed:", err)
		os.Exit(1)
	}
	st, _ := os.Stat(file)
	fmt.Printf("%s for %s: signature and hash verified, %d bytes\n", v, update.Platform(), st.Size())
}
