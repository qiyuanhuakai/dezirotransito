package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type releaseRoundTrip func(*http.Request) (*http.Response, error)

func (f releaseRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func releaseResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Status: http.StatusText(code), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestUpdatePreviewWithoutRESTQuota(t *testing.T) {
	for _, offline := range []bool{true, false} {
		apiCalls := 0
		client := http.Client{Transport: releaseTransport{releaseRoundTrip(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Host {
			case "api.github.com":
				apiCalls++
				return releaseResponse(200, `[{"tag_name":"v0.4.1"}]`), nil
			case "github.com":
				if req.URL.Path != releasePath+".atom" || req.Header.Get("Authorization") != "" {
					t.Fatal(req.URL)
				}
				if offline {
					return releaseResponse(503, ""), nil
				}
				return releaseResponse(200, `<feed xmlns="http://www.w3.org/2005/Atom"><entry><link href="https://github.com/qiyuanhuakai/dezirotransito/releases/tag/v0.5.0-rc1"/></entry><entry><link href="https://example.org/releases/tag/v8.0.0"/></entry></feed>`), nil
			}
			return nil, fmt.Errorf("unexpected %s", req.URL)
		})}}
		req, _ := http.NewRequest("GET", "https://api.github.com"+apiReleases+"?per_page=100&page=1", nil)
		req.Header.Set("Authorization", "test")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || offline && (apiCalls != 1 || !strings.Contains(string(b), "v0.4.1")) || !offline && (apiCalls != 0 || string(b) != `[{"tag_name":"v0.5.0-rc1","prerelease":true}]`) {
			t.Fatal(apiCalls, string(b), err)
		}
	}
}

func TestUpdateDirectAndForbidden(t *testing.T) {
	for _, path := range []string{
		"/latest/download/update-windows-amd64.json",
		"/download/v0.4.2/dezirotransito-0.4.2-windows-amd64.mygo-update",
		"/download/v0.4.2/dezirotransito_0.4.2_arm64.deb",
		"/download/v0.4.2/dezirotransito-0.4.2-1.x86_64.rpm",
		"/download/v0.4.2/dezirotransito-bin-0.4.2-1-aarch64.pkg.tar.zst",
	} {
		for _, forbidden := range []bool{true, false} {
			name := path[strings.LastIndexByte(path, '/')+1:]
			calls := 0
			client := http.Client{Transport: releaseTransport{releaseRoundTrip(func(req *http.Request) (*http.Response, error) {
				calls++
				switch req.URL.Path {
				case releasePath + path:
					if forbidden {
						return releaseResponse(403, ""), nil
					}
				case apiReleases + "/latest", apiReleases + "/tags/v0.4.2":
					return releaseResponse(200, fmt.Sprintf(`{"assets":[{"id":42,"name":%q}]}`, name)), nil
				case apiReleases + "/assets/42":
					if req.Header.Get("Accept") != "application/octet-stream" {
						t.Fatal(req.Header)
					}
					resp := releaseResponse(302, "")
					resp.Header.Set("Location", "https://release-assets.githubusercontent.com/data")
					return resp, nil
				case "/data":
				default:
					t.Fatal(req.URL)
				}
				return releaseResponse(200, "ok"), nil
			})}}
			resp, err := client.Get("https://github.com" + releasePath + path)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 200 || forbidden && calls != 4 || !forbidden && calls != 1 {
				t.Fatal(resp.Status, calls)
			}
		}
	}
}

// Opt-in test of public metadata only. Never install anything from a test.
func TestLiveUpdateDiscovery(t *testing.T) {
	if os.Getenv("DEZIRO_TEST_LIVE_UPDATE") != "1" {
		t.Skip("offline")
	}
	client := updateClient()
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	for _, url := range []string{"https://api.github.com" + apiReleases + "?per_page=100&page=1", "https://github.com" + releasePath + "/latest/download/update-windows-amd64.json"} {
		req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
		req.Header.Set("User-Agent", "mygo-updater")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || !json.Valid(raw) {
			t.Fatal(url, resp.Status, err)
		}
		if strings.Contains(url, "api.github.com") {
			var list []struct {
				Tag string `json:"tag_name"`
			}
			if json.Unmarshal(raw, &list) != nil || len(list) == 0 || !releaseTag.MatchString(list[0].Tag) {
				t.Fatal("no release")
			}
			t.Log("preview", list[0].Tag)
		} else {
			var manifest struct{ Version, Signature, URL string }
			if json.Unmarshal(raw, &manifest) != nil || manifest.Version == "" || manifest.Signature == "" || manifest.URL == "" {
				t.Fatal("no manifest")
			}
			t.Log("stable", manifest.Version)
		}
	}
}
