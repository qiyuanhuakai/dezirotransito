package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirotransito/internal/linuxpkg"
)

// Exercise the same tag-only collection path as CI without any release secret.
func TestCollectSignedLinuxPackages(t *testing.T) {
	t.Chdir(t.TempDir())
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := config{Name: linuxpkg.Name, Version: "0.5.0-rc10"}
	c.Updates.PublicKey = base64.StdEncoding.EncodeToString(pub)
	c.Updates.GitHub = "example/test"
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("GITHUB_REF", "refs/tags/v"+c.Version)
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range c.installers("linux") {
		write(filepath.Join("dist", "assets", strings.Replace(name, ".rc", "~rc", 1)), []byte(name))
	}
	for _, target := range targets["linux"] {
		dir := filepath.Join("dist", target)
		data := []byte("archive " + target)
		sum := sha256.Sum256(data)
		raw, err := json.Marshal(map[string]any{"version": c.Version, "signature": ed25519.Sign(key, sum[:]), "size": len(data)})
		if err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(dir, c.Name+"-"+c.Version+"-"+target+".tar.gz"), data)
		write(filepath.Join(dir, "update-"+target+".json"), raw)
	}
	if err := c.collect("linux"); err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		target := "linux-" + arch
		raw, err := os.ReadFile(filepath.Join("packages", "update-"+target+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.checkManifest(raw, filepath.Join("packages", c.payload(target))); err != nil {
			t.Fatal(err)
		}
		if err := c.verifyLinuxPackages(raw, arch); err != nil {
			t.Fatal(err)
		}
		if err := c.verifyLinuxPackages(raw, "other"); err == nil {
			t.Fatal("accepted another architecture")
		}
		for _, format := range linuxpkg.Formats {
			p := linuxpkg.Package{Version: c.Version, Arch: arch, Format: format}
			path := filepath.Join("packages", p.Filename())
			write(path, []byte("tampered"))
			if err := c.verifyLinuxPackages(raw, arch); err == nil {
				t.Fatal("accepted modified", path)
			}
			write(path, []byte(p.Filename()))
		}
	}
	t.Setenv("MYGO_UPDATER_PRIVATE_KEY", "")
	if _, err := c.signLinuxPackages("amd64"); err == nil {
		t.Fatal("unsigned release allowed")
	}
}
