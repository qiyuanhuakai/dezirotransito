// Package linuxpkg describes the signed native packages carried in a
// Linux MyGo update manifest. Both the release tool and the app use it.
package linuxpkg

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/mod/semver"
)

const (
	Name       = "dezirotransito"
	Executable = "/opt/" + Name + "/" + Name
	MaxSize    = 512 << 20
)

var Formats = [...]string{"deb", "rpm", "arch"}

type Package struct {
	Version   string `json:"version"`
	Arch      string `json:"arch"`
	Format    string `json:"format"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

// File names are derived locally. The manifest cannot supply an installer
// command, a download host or a path to write as root.
func (p Package) Filename() string {
	cpu := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[p.Arch]
	if cpu == "" || semver.Canonical("v"+p.Version) != "v"+p.Version {
		return ""
	}
	switch p.Format {
	case "deb":
		return Name + "_" + strings.ReplaceAll(p.Version, "-", ".") + "_" + p.Arch + ".deb"
	case "rpm":
		return Name + "-" + strings.Replace(p.Version, "-", ".", 1) + "-1." + cpu + ".rpm"
	case "arch":
		return Name + "-bin-" + strings.ReplaceAll(p.Version, "-", "_") + "-1-" + cpu + ".pkg.tar.zst"
	}
	return ""
}

func (p Package) signedData() []byte {
	return []byte(fmt.Sprintf("dezirotransito/linux-package/v1\n%s\n%s\n%s\n%d\n%s\n", p.Version, p.Arch, p.Format, p.Size, p.SHA256))
}

func (p *Package) Sign(key ed25519.PrivateKey) {
	p.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, p.signedData()))
}

func (p Package) Verify(key ed25519.PublicKey, version, arch, format string) error {
	sig, err := base64.StdEncoding.DecodeString(p.Signature)
	digest, hexErr := hex.DecodeString(p.SHA256)
	if err != nil || hexErr != nil || len(digest) != sha256.Size || p.Size <= 0 || p.Size > MaxSize ||
		p.Version != version || p.Arch != arch || p.Format != format || p.Filename() == "" ||
		len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, p.signedData(), sig) {
		return errors.New("invalid Linux package signature or target")
	}
	return nil
}

// CopyVerified bounds input even if an HTTP response or pipe has no length.
func (p Package) CopyVerified(dst io.Writer, src io.Reader) error {
	if p.Size <= 0 || p.Size > MaxSize {
		return errors.New("invalid package size")
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(src, p.Size+1))
	if err != nil {
		return err
	}
	if n != p.Size || hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return errors.New("Linux package checksum mismatch")
	}
	return nil
}
