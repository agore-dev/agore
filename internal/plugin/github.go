package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/agore-dev/agore/internal/version"
)

// DefaultGitHubAPI is the base URL of the GitHub REST API.
const DefaultGitHubAPI = "https://api.github.com"

// Asset is a release asset from the GitHub Releases API.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	URL                string `json:"url"`
	Size               int64  `json:"size"`
}

// DownloadURL returns the browser download URL, falling back to the API URL.
func (a Asset) DownloadURL() string {
	if a.BrowserDownloadURL != "" {
		return a.BrowserDownloadURL
	}
	return a.URL
}

// Release is a GitHub release.
type Release struct {
	TagName    string          `json:"tag_name"`
	Name       string          `json:"name"`
	Draft      bool            `json:"draft"`
	Prerelease bool            `json:"prerelease"`
	Assets     []Asset         `json:"assets"`
	Version    version.Version `json:"-"`
}

// GitHubClient talks to the GitHub Releases API.
type GitHubClient struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
	UserAgent  string
}

// NewGitHubClient creates a client. An empty baseURL selects api.github.com.
func NewGitHubClient(baseURL, token string) *GitHubClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultGitHubAPI
	}
	return &GitHubClient{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		Token:      token,
		HTTPClient: &http.Client{Timeout: 60 * time.Second},
		UserAgent:  "agore/" + version.BuildVersion,
	}
}

type apiError struct {
	StatusCode int
	URL        string
	Body       string
}

func (e *apiError) Error() string {
	msg := strings.TrimSpace(e.Body)
	if len(msg) > 200 {
		msg = msg[:200]
	}
	if msg != "" {
		return fmt.Sprintf("GitHub API %s returned HTTP %d: %s", e.URL, e.StatusCode, msg)
	}
	return fmt.Sprintf("GitHub API %s returned HTTP %d", e.URL, e.StatusCode)
}

func (c *GitHubClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (c *GitHubClient) newRequest(ctx context.Context, method, rawURL, accept string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	ua := c.UserAgent
	if ua == "" {
		ua = "agore/" + version.BuildVersion
	}
	req.Header.Set("User-Agent", ua)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	return req, nil
}

func (c *GitHubClient) getJSON(ctx context.Context, path string, out any) error {
	rawURL := c.BaseURL + path
	req, err := c.newRequest(ctx, http.MethodGet, rawURL, "application/vnd.github+json")
	if err != nil {
		return fmt.Errorf("create GitHub request: %w", err)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("request %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return fmt.Errorf("read response %s: %w", rawURL, err)
	}
	if resp.StatusCode != http.StatusOK {
		return &apiError{StatusCode: resp.StatusCode, URL: rawURL, Body: string(body)}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode GitHub response %s: %w", rawURL, err)
	}
	return nil
}

func releasePath(owner, repo, suffix string) string {
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/releases" + suffix
}

// ResolveRelease finds the best release matching constraint. It accepts both
// "v<version>" and "<version>" git tags, ignores drafts and prereleases, and
// picks the highest stable semver satisfying the constraint.
func (c *GitHubClient) ResolveRelease(ctx context.Context, owner, repo string, constraint version.Constraint) (Release, error) {
	if constraint.Kind == version.ConstraintLatest {
		var latest Release
		err := c.getJSON(ctx, releasePath(owner, repo, "/latest"), &latest)
		if err == nil {
			v, parseErr := version.ParseReleaseTag(latest.TagName)
			if parseErr == nil && !latest.Draft && !latest.Prerelease && !v.IsPrerelease() && constraint.Matches(v) {
				latest.Version = v
				return latest, nil
			}
			// Latest endpoint returned something unusable; fall back to the list.
		} else {
			var apiErr *apiError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
				return Release{}, err
			}
		}
		return c.resolveFromList(ctx, owner, repo, constraint)
	}
	return c.resolveFromList(ctx, owner, repo, constraint)
}

func (c *GitHubClient) resolveFromList(ctx context.Context, owner, repo string, constraint version.Constraint) (Release, error) {
	var releases []Release
	if err := c.getJSON(ctx, releasePath(owner, repo, "?per_page=100"), &releases); err != nil {
		return Release{}, err
	}
	var best Release
	found := false
	for _, rel := range releases {
		if rel.Draft || rel.Prerelease {
			continue
		}
		v, err := version.ParseReleaseTag(rel.TagName)
		if err != nil || v.IsPrerelease() {
			continue
		}
		if !constraint.Matches(v) {
			continue
		}
		if !found || v.Compare(best.Version) > 0 {
			rel.Version = v
			best = rel
			found = true
		}
	}
	if !found {
		return Release{}, fmt.Errorf("no stable release of %s/%s matches %s", owner, repo, constraintDisplay(constraint))
	}
	return best, nil
}

func constraintDisplay(c version.Constraint) string {
	if c.Kind == version.ConstraintLatest {
		return "latest"
	}
	return c.String()
}

// GetBytes downloads a small release asset (such as checksums.txt) with a size
// limit.
func (c *GitHubClient) GetBytes(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	if rawURL == "" {
		return nil, fmt.Errorf("missing download URL")
	}
	req, err := c.newRequest(ctx, http.MethodGet, rawURL, "application/octet-stream")
	if err != nil {
		return nil, fmt.Errorf("create download request: %w", err)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, &apiError{StatusCode: resp.StatusCode, URL: rawURL, Body: string(body)}
	}
	if limit <= 0 {
		limit = 10 << 20
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", rawURL, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download %s exceeds %d bytes", rawURL, limit)
	}
	return data, nil
}

// Download streams a release asset into w and returns the number of bytes
// copied.
func (c *GitHubClient) Download(ctx context.Context, rawURL string, w io.Writer) (int64, error) {
	if rawURL == "" {
		return 0, fmt.Errorf("missing download URL")
	}
	req, err := c.newRequest(ctx, http.MethodGet, rawURL, "application/octet-stream")
	if err != nil {
		return 0, fmt.Errorf("create download request: %w", err)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, fmt.Errorf("download %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return 0, &apiError{StatusCode: resp.StatusCode, URL: rawURL, Body: string(body)}
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, 1<<30))
	if err != nil {
		return n, fmt.Errorf("download %s: %w", rawURL, err)
	}
	return n, nil
}
