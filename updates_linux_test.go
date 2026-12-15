package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"testing"

	"github.com/qiyuanhuakai/dezirotransito/internal/linuxpkg"
)

func TestLinuxPackageOwner(t *testing.T) {
	const name = linuxpkg.Name
	for _, tc := range []struct{ format, owner string }{
		{"deb", name + ":" + runtime.GOARCH + ": " + linuxpkg.Executable},
		{"rpm", name + " 0.5.0~rc10"},
		{"arch", name + "-bin"},
		{"", "another-package"},
	} {
		got, err := queryLinuxPackage(func(tool string, args ...string) string {
			switch tool {
			case "dpkg-query":
				if args[0] == "-W" {
					return "0.5.0~rc10"
				}
				if tc.format == "deb" {
					return tc.owner
				}
			case "rpm":
				if tc.format == "rpm" {
					return tc.owner
				}
			case "pacman":
				if args[0] == "-Q" {
					return name + "-bin 0.5.0_rc10-1"
				}
				return tc.owner
			}
			return ""
		})
		if tc.format == "" {
			if err == nil {
				t.Fatal("foreign package accepted")
			}
		} else if err != nil || got.Format != tc.format || got.Version != "0.5.0-rc10" {
			t.Fatal(tc, got, err)
		}
	}
}

func TestLinuxPackageDiscovery(t *testing.T) {
	if len(linuxUpdateKey()) != ed25519.PublicKeySize {
		t.Fatal("missing update key")
	}
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range linuxpkg.Formats {
		for _, channel := range []string{updateStable, updatePreview} {
			v, base := "0.5.0", "/latest/download/"
			if channel == updatePreview {
				v, base = "0.5.0-rc10", "/download/v0.5.0-rc10/"
			}
			p := linuxpkg.Package{Version: v, Arch: runtime.GOARCH, Format: format, Size: 4, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("data")))}
			p.Sign(key)
			client := &http.Client{Transport: releaseRoundTrip(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case apiReleases:
					return releaseResponse(200, `[{"tag_name":"v0.5.0-rc9"},{"tag_name":"v0.5.0-rc10"},{"tag_name":"v1.0.0","draft":true}]`), nil
				case releasePath + base + "update-linux-" + runtime.GOARCH + ".json":
					raw, _ := json.Marshal(map[string]any{"version": v, "linuxPackages": map[string]linuxpkg.Package{format: p}})
					return releaseResponse(200, string(raw)), nil
				default:
					t.Fatal(r.URL)
					return nil, nil
				}
			})}
			discover := func(current string) (*linuxpkg.Package, error) {
				return checkLinuxPackage(context.Background(), client, channel, current, format, pub)
			}
			got, err := discover("0.5.0-rc9")
			if err != nil || got == nil || *got != p {
				t.Fatal(channel, format, got, err)
			}
			p.Signature = ""
			if _, err := discover("0.4.4"); err == nil {
				t.Fatal("accepted unsigned upgrade")
			}
			for _, current := range []string{v, "0.5.1"} {
				if next, err := discover(current); err != nil || next != nil {
					t.Fatal("offered reinstall or downgrade", current, next, err)
				}
			}
		}
	}
}

func TestLinuxPackageDownloadAndRecheck(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	p := linuxpkg.Package{Version: "0.5.0", Arch: runtime.GOARCH, Format: "deb", Size: 4, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("data")))}
	p.Sign(key)
	for _, data := range []string{"data", "oops", "da", "dataX"} {
		client := &http.Client{Transport: releaseRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != githubReleases+"/download/v0.5.0/"+p.Filename() {
				t.Fatal(r.URL)
			}
			return releaseResponse(200, data), nil
		})}
		var received int64
		f, err := downloadLinuxPackage(context.Background(), client, p, func(n, _ int64) { received = n })
		if data == "data" {
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := os.Stat(f.Name()); !os.IsNotExist(err) {
				t.Fatal("download path still exists")
			}
			raw, err := io.ReadAll(f)
			if err != nil || string(raw) != data || received != p.Size {
				t.Fatal(raw, received, err)
			}
		} else {
			if err == nil || f != nil {
				t.Fatal("accepted bad download")
			}
			// A modified pipe must fail before querying or invoking the system manager.
			var in bytes.Buffer
			if err := json.NewEncoder(&in).Encode(p); err != nil {
				t.Fatal(err)
			}
			in.WriteString(data)
			if err := installLinuxStream(&in, pub); err == nil || err.Error() != "Linux package checksum mismatch" {
				t.Fatal(err)
			}
		}
	}
}

func TestLinuxRejectsPackageRedirect(t *testing.T) {
	client := &http.Client{Transport: releaseRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "github.com" {
			t.Fatal("unexpected request", r.URL)
		}
		resp := releaseResponse(302, "")
		resp.Header.Set("Location", "https://other.invalid/bad")
		return resp, nil
	})}
	if _, err := linuxReleaseGET(context.Background(), client, githubReleases); err == nil {
		t.Fatal("followed foreign redirect")
	}
}

func TestLinuxAuthorizationFailures(t *testing.T) {
	// Run only a test process as the authorization agent. No polkit interaction.
	switch os.Getenv("DEZIRO_TEST_AGENT") {
	case "dismiss":
		os.Exit(126)
	case "unavailable":
		os.Exit(127)
	}
	for _, agent := range []string{"dismiss", "unavailable", "missing"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLinuxAuthorizationFailures$")
		cmd.Env = append(os.Environ(), "DEZIRO_TEST_AGENT="+agent)
		if agent == "missing" {
			cmd = exec.Command(t.TempDir() + "/pkexec")
		}
		err := runLinuxAuthorization(cmd, linuxpkg.Package{}, bytes.NewReader(nil))
		if agent == "dismiss" {
			if !errors.Is(err, context.Canceled) {
				t.Fatal(agent, err)
			}
		} else if err == nil || err.Error() != missingLinuxAuthorization().Error() {
			t.Fatal(agent, err)
		}
	}
}
