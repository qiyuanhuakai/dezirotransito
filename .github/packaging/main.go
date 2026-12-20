// Command packaging prepares installers and validates the files served to the updater.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirotransito/internal/linuxpkg"
)

type config struct {
	Name, Version, License string
	Updates                struct{ PublicKey, GitHub string }
}

var targets = map[string][]string{
	"windows":      {"windows-amd64", "windows-arm64"},
	"linux":        {"linux-amd64", "linux-arm64"},
	"darwin-amd64": {"darwin-amd64", "darwin-universal"},
	"darwin-arm64": {"darwin-arm64"},
}

func (c config) installers(group string) []string {
	n, v := c.Name, c.Version
	switch group {
	case "windows":
		return []string{n + "-setup-" + v + "-amd64.exe", n + "-setup-" + v + "-arm64.exe"}
	case "darwin-amd64", "darwin-arm64":
		return []string{n + "-" + v + "-" + strings.TrimPrefix(group, "darwin-") + ".dmg"}
	default:
		var files []string
		for _, format := range linuxpkg.Formats {
			for _, arch := range []string{"amd64", "arm64"} {
				p := linuxpkg.Package{Version: v, Arch: arch, Format: format}
				files = append(files, p.Filename())
			}
		}
		return append(files, n+"-"+v+"-aur.src.tar.gz")
	}
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, in)
	err = errors.Join(err, out.Close())
	if err == nil && n == 0 {
		return fmt.Errorf("empty file: %s", from)
	}
	return err
}
func digest(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}
func (c config) payload(target string) string {
	return c.Name + "-" + c.Version + "-" + target + ".mygo-update"
}
func (c config) releaseURL(name string) string {
	return "https://github.com/" + c.Updates.GitHub + "/releases/download/v" + c.Version + "/" + name
}

func (c config) checkManifest(raw []byte, path string) error {
	var m struct {
		Version, Signature string
		Size               int64
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	stat, err := os.Stat(path)
	if err != nil {
		return err
	}
	if stat.Size() != m.Size || m.Size <= 0 || m.Version != c.Version {
		return fmt.Errorf("wrong size or version for %s", path)
	}
	key, err := base64.StdEncoding.DecodeString(c.Updates.PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("invalid updater public key")
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil {
		return err
	}
	sum, err := digest(path)
	if err != nil {
		return err
	}
	if !ed25519.Verify(key, sum, sig) {
		return fmt.Errorf("invalid update signature: %s", path)
	}
	return nil
}

func (c config) collect(group string) error {
	if err := os.MkdirAll("packages", 0755); err != nil {
		return err
	}
	paths, err := filepath.Glob("dist/*/*")
	if err != nil {
		return err
	}
	for _, name := range c.installers(group) {
		var matches []string
		for _, path := range paths {
			base := filepath.Base(path)
			if strings.HasSuffix(base, ".deb") || strings.HasSuffix(base, ".rpm") {
				base = strings.ReplaceAll(base, "~", ".")
			}
			if base == name {
				matches = append(matches, path)
			}
		}
		if len(matches) != 1 {
			return fmt.Errorf("expected one installer %s, found %v", name, matches)
		}
		if err := copyFile(matches[0], filepath.Join("packages", name)); err != nil {
			return err
		}
	}
	if !strings.HasPrefix(os.Getenv("GITHUB_REF"), "refs/tags/v") {
		return nil
	}
	for _, target := range targets[group] {
		stage := filepath.Join("dist", target)
		name := "update-" + target + ".json"
		raw, err := os.ReadFile(filepath.Join(stage, name))
		if err != nil {
			return err
		}
		path := filepath.Join(stage, c.Name+"-"+c.Version+"-"+target+".tar.gz")
		if err := c.checkManifest(raw, path); err != nil {
			return err
		}
		payload := c.payload(target)
		if err := copyFile(path, filepath.Join("packages", payload)); err != nil {
			return err
		}
		// Preserve notes, dates and any additional fields from MyGo's manifest.
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
		if group == "linux" {
			fields["linuxPackages"], err = c.signLinuxPackages(strings.TrimPrefix(target, "linux-"))
			if err != nil {
				return err
			}
		}
		fields["url"], err = json.Marshal(c.releaseURL(payload))
		if err != nil {
			return err
		}
		raw, err = json.MarshalIndent(fields, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join("packages", name), append(raw, '\n'), 0644); err != nil {
			return err
		}
	}
	return nil
}
func (c config) verify() error {
	var expected []string
	for group, list := range targets {
		expected = append(expected, c.installers(group)...)
		for _, target := range list {
			name, payload := "update-"+target+".json", c.payload(target)
			expected = append(expected, name, payload)
			raw, err := os.ReadFile(filepath.Join("packages", name))
			if err != nil {
				return err
			}
			if err := c.checkManifest(raw, filepath.Join("packages", payload)); err != nil {
				return err
			}
			if group == "linux" {
				if err := c.verifyLinuxPackages(raw, strings.TrimPrefix(target, "linux-")); err != nil {
					return err
				}
			}
			var m struct{ URL string }
			if err := json.Unmarshal(raw, &m); err != nil {
				return err
			}
			if m.URL != c.releaseURL(payload) {
				return fmt.Errorf("invalid URL in %s", name)
			}
		}
	}
	entries, err := os.ReadDir("packages")
	if err != nil {
		return err
	}
	var actual []string
	for _, f := range entries {
		s, err := f.Info()
		if err != nil {
			return err
		}
		if !s.Mode().IsRegular() || s.Size() == 0 {
			return fmt.Errorf("invalid asset %s", f.Name())
		}
		actual = append(actual, f.Name())
	}
	slices.Sort(expected)
	if !slices.Equal(expected, actual) {
		return fmt.Errorf("expected %v, got %v", expected, actual)
	}
	return nil
}
func run() error {
	if len(os.Args) >= 2 && os.Args[1] == "build-windows" {
		return buildWindows(os.Args[2:])
	}
	if len(os.Args) != 2 {
		return errors.New("usage: packaging <build-windows|windows|linux|darwin-amd64|darwin-arm64|arch|verify|publish>")
	}
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		return err
	}
	var c config
	if err := json.Unmarshal(raw, &c); err != nil {
		return err
	}
	switch mode := os.Args[1]; mode {
	case "publish":
		return c.publish()
	case "verify":
		return c.verify()
	case "arch":
		return c.buildArch()
	default:
		if _, ok := targets[mode]; !ok {
			return fmt.Errorf("unknown target %q", mode)
		}
		return c.collect(mode)
	}
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
