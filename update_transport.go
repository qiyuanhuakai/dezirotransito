package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

const (
	updateRepo  = "qiyuanhuakai/dezirotransito"
	releasePath = "/" + updateRepo + "/releases"
	apiReleases = "/repos/" + updateRepo + "/releases"
)

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// Keep MyGo's platform choice, version checks, HTTP deadlines, redirect
// policy and signature verification. Only adapt GitHub release discovery.
type releaseTransport struct{ http.RoundTripper }

func (t releaseTransport) CloseIdleConnections() {
	if c, ok := t.RoundTripper.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func (t releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL
	if req.Method != "GET" || u.Scheme != "https" {
		return t.RoundTripper.RoundTrip(req)
	}
	// MyGo requests this list only for the preview channel. The public Atom
	// feed includes prereleases and doesn't consume the shared REST quota.
	if u.Host == "api.github.com" && u.Path == apiReleases && u.Query().Get("page") == "1" {
		if data, err := t.previewList(req); err == nil {
			return &http.Response{Request: req, StatusCode: 200, Status: "200 OK", Header: http.Header{"Content-Type": {"application/json"}}, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data))}, nil
		}
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
	}
	resp, err := t.RoundTripper.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusForbidden || u.Host != "github.com" {
		return resp, err
	}
	// If direct release downloads are denied, use the GitHub asset API.
	// Do not change the requested repository, release or filename.
	endpoint, name, ok := releaseAsset(u.Path)
	if !ok {
		return resp, nil
	}
	alt, altErr := t.asset(req, endpoint, name)
	if altErr != nil {
		return resp, nil
	}
	resp.Body.Close()
	return alt, nil
}

// Auxiliary requests go only to the fixed project URLs. Never forward
// credentials, cookies or arbitrary URLs supplied by a feed.
func (t releaseTransport) get(req *http.Request, url, accept string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(req.Context(), "GET", url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "dezirotransito-updater")
	r.Header.Set("Accept", accept)
	return t.RoundTripper.RoundTrip(r)
}

func (t releaseTransport) previewList(req *http.Request) ([]byte, error) {
	resp, err := t.get(req, "https://github.com"+releasePath+".atom", "application/atom+xml")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Atom: %s", resp.Status)
	}
	var feed struct {
		XMLName xml.Name `xml:"feed"`
		Entries []struct {
			Links []struct {
				Href string `xml:"href,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&feed); err != nil {
		return nil, err
	}
	type entry struct {
		Tag     string `json:"tag_name"`
		Preview bool   `json:"prerelease"`
	}
	var list []entry
	for _, e := range feed.Entries {
		for _, link := range e.Links {
			tag, ok := strings.CutPrefix(link.Href, "https://github.com"+releasePath+"/tag/")
			if ok && releaseTag.MatchString(tag) {
				list = append(list, entry{tag, strings.Contains(tag, "-")})
				break
			}
		}
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("empty release feed")
	}
	return json.Marshal(list)
}

func releaseAsset(path string) (string, string, bool) {
	suffix, ok := strings.CutPrefix(path, releasePath+"/")
	parts := strings.Split(suffix, "/")
	if !ok || len(parts) != 3 {
		return "", "", false
	}
	name := parts[2]
	isPackage := strings.HasPrefix(name, "dezirotransito_") && strings.HasSuffix(name, ".deb") ||
		strings.HasPrefix(name, "dezirotransito-") && (strings.HasSuffix(name, ".rpm") || strings.HasSuffix(name, ".pkg.tar.zst"))
	if !(isPackage || strings.HasPrefix(name, "update-") && strings.HasSuffix(name, ".json") || strings.HasPrefix(name, "dezirotransito-") && strings.HasSuffix(name, ".mygo-update")) {
		return "", "", false
	}
	if parts[0] == "latest" && parts[1] == "download" {
		return "/latest", name, true
	}
	if parts[0] == "download" && releaseTag.MatchString(parts[1]) {
		return "/tags/" + parts[1], name, true
	}
	return "", "", false
}

func (t releaseTransport) asset(req *http.Request, endpoint, name string) (*http.Response, error) {
	const api = "https://api.github.com" + apiReleases
	resp, err := t.get(req, api+endpoint, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub: %s", resp.Status)
	}
	var release struct {
		Assets []struct {
			ID   int64
			Name string
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&release); err != nil {
		return nil, err
	}
	for _, item := range release.Assets {
		if item.Name == name && item.ID > 0 {
			return t.get(req, fmt.Sprintf("%s/assets/%d", api, item.ID), "application/octet-stream")
		}
	}
	return nil, fmt.Errorf("missing asset %s", name)
}
