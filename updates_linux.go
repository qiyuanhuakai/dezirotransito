package main

import (
	"context"
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/qiyuanhuakai/dezirotransito/internal/app"
	"github.com/qiyuanhuakai/dezirotransito/internal/linuxpkg"
	"golang.org/x/mod/semver"
)

//go:embed mygo.json
var linuxUpdateConfig []byte

func linuxUpdateKey() ed25519.PublicKey {
	var config struct{ Updates struct{ PublicKey string } }
	if json.Unmarshal(linuxUpdateConfig, &config) != nil {
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(config.Updates.PublicKey)
	if err != nil {
		return nil
	}
	return key
}

var compactRC = regexp.MustCompile(`-rc([1-9][0-9]*|0)$`)

func newerLinuxVersion(candidate, current string) bool {
	normalize := func(v string) string { return compactRC.ReplaceAllString("v"+v, "-rc.$1") }
	return semver.Canonical("v"+candidate) == "v"+candidate && semver.IsValid("v"+current) &&
		semver.Compare(normalize(candidate), normalize(current)) > 0
}

func checkAppUpdate(ctx context.Context, client *http.Client, channel string) (*mygo.Update, packageInstallFunc, error) {
	path, err := app.ExecutablePath()
	if err != nil {
		return nil, nil, err
	}
	if path != linuxpkg.Executable {
		next, err := mygo.Updater.Check(ctx)
		return next, nil, err
	}
	installed, err := installedLinuxPackage(ctx)
	if err != nil {
		return nil, nil, err
	}
	current := app.Version
	if newerLinuxVersion(installed.Version, current) {
		current = installed.Version
	}
	p, err := checkLinuxPackage(ctx, client, channel, current, installed.Format, linuxUpdateKey())
	if err != nil || p == nil {
		return nil, nil, err
	}
	install := func(ctx context.Context, client *http.Client, report func(int64, int64), beforeAuthorization func()) error {
		if _, err := exec.LookPath(pkexecPath); err != nil {
			return missingLinuxAuthorization()
		}
		f, err := downloadLinuxPackage(ctx, client, *p, report)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := ctx.Err(); err != nil {
			return err
		}
		beforeAuthorization()
		return authorizeLinuxPackage(*p, f)
	}
	return &mygo.Update{Version: p.Version}, install, nil
}

func linuxReleaseGET(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "dezirotransito-updater")
	c := *client
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		u := req.URL
		if len(via) >= 10 || u.Scheme != "https" || u.User != nil ||
			!(u.Host == "github.com" || u.Host == "api.github.com" || strings.HasSuffix(u.Host, ".githubusercontent.com")) {
			return errors.New("unexpected package update redirect")
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func linuxReleaseJSON(ctx context.Context, client *http.Client, url string, out any) error {
	body, err := linuxReleaseGET(ctx, client, url)
	if err != nil {
		return err
	}
	defer body.Close()
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return err
	}
	if len(raw) > limit {
		return errors.New("oversized release metadata")
	}
	return json.Unmarshal(raw, out)
}

const githubReleases = "https://github.com" + releasePath

func checkLinuxPackage(ctx context.Context, client *http.Client, channel, current, format string, key ed25519.PublicKey) (*linuxpkg.Package, error) {
	base := githubReleases + "/latest/download/"
	var target string
	if channel == updatePreview {
		var releases []struct {
			Tag   string `json:"tag_name"`
			Draft bool
		}
		if err := linuxReleaseJSON(ctx, client, "https://api.github.com"+apiReleases+"?per_page=100&page=1", &releases); err != nil {
			return nil, err
		}
		target = current
		for _, r := range releases {
			if !r.Draft && releaseTag.MatchString(r.Tag) && newerLinuxVersion(r.Tag[1:], target) {
				target = r.Tag[1:]
			}
		}
		if target == current {
			return nil, nil
		}
		base = githubReleases + "/download/v" + target + "/"
	}
	var m struct {
		Version       string
		LinuxPackages map[string]linuxpkg.Package
	}
	if err := linuxReleaseJSON(ctx, client, base+"update-linux-"+runtime.GOARCH+".json", &m); err != nil {
		return nil, err
	}
	if semver.Canonical("v"+m.Version) != "v"+m.Version || target != "" && target != m.Version ||
		channel != updatePreview && semver.Prerelease("v"+m.Version) != "" {
		return nil, errors.New("unexpected Linux release version")
	}
	if !newerLinuxVersion(m.Version, current) {
		return nil, nil
	}
	p := m.LinuxPackages[format]
	if err := p.Verify(key, m.Version, runtime.GOARCH, format); err != nil {
		return nil, err
	}
	return &p, nil
}

type packageProgress struct {
	received, total int64
	report          func(int64, int64)
}

func (w *packageProgress) Write(data []byte) (int, error) {
	w.received += int64(len(data))
	w.report(w.received, w.total)
	return len(data), nil
}

func downloadLinuxPackage(ctx context.Context, client *http.Client, p linuxpkg.Package, report func(int64, int64)) (*os.File, error) {
	body, err := linuxReleaseGET(ctx, client, githubReleases+"/download/v"+p.Version+"/"+p.Filename())
	if err != nil {
		return nil, err
	}
	defer body.Close()
	f, err := os.CreateTemp("", "deziro-update-*")
	if err != nil {
		return nil, err
	}
	// Keep only our descriptor, including while the user is authenticating.
	if err = os.Remove(f.Name()); err == nil {
		err = p.CopyVerified(io.MultiWriter(f, &packageProgress{total: p.Size, report: report}), body)
	}
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
