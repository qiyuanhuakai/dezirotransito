package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/qiyuanhuakai/dezirotransito/internal/linuxpkg"
)

func (c config) signLinuxPackages(arch string) (json.RawMessage, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("MYGO_UPDATER_PRIVATE_KEY")))
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return nil, errors.New("missing or invalid Linux update signing key")
	}
	key := ed25519.PrivateKey(raw)
	if base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)) != c.Updates.PublicKey {
		return nil, errors.New("Linux update key does not match mygo.json")
	}
	packages := make(map[string]linuxpkg.Package)
	for _, format := range linuxpkg.Formats {
		p := linuxpkg.Package{Version: c.Version, Arch: arch, Format: format}
		path := filepath.Join("packages", p.Filename())
		stat, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		sum, err := digest(path)
		if err != nil {
			return nil, err
		}
		p.Size, p.SHA256 = stat.Size(), hex.EncodeToString(sum)
		p.Sign(key)
		packages[format] = p
	}
	return json.Marshal(packages)
}

func (c config) verifyLinuxPackages(raw []byte, arch string) error {
	var m struct{ LinuxPackages map[string]linuxpkg.Package }
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	key, err := base64.StdEncoding.DecodeString(c.Updates.PublicKey)
	if err != nil {
		return err
	}
	for _, format := range linuxpkg.Formats {
		p := m.LinuxPackages[format]
		if err := p.Verify(key, c.Version, arch, format); err != nil {
			return fmt.Errorf("%s/%s: %w", arch, format, err)
		}
		f, err := os.Open(filepath.Join("packages", p.Filename()))
		if err != nil {
			return err
		}
		err = p.CopyVerified(io.Discard, f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", p.Filename(), err)
		}
	}
	return nil
}
