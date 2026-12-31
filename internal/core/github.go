package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

const apiBase = "https://api.github.com"

type githubClient struct {
	token string
	http  *http.Client
}

type release struct {
	ID        int64   `json:"id"`
	TagName   string  `json:"tag_name"`
	HTMLURL   string  `json:"html_url"`
	UploadURL string  `json:"upload_url"`
	Assets    []asset `json:"assets"`
}

type asset struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	Size  int64  `json:"size"`
}

type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("GitHub API %d: %s", e.Status, e.Message)
}

func isStatus(err error, status int) bool {
	var apiErr *apiError
	return errors.As(err, &apiErr) && apiErr.Status == status
}

func retryable(err error) bool {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500 || apiErr.Status == http.StatusTooManyRequests
	}
	return true
}

func githubToken() (string, error) {
	for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(name)); token != "" {
			return token, nil
		}
	}
	out, err := exec.Command("gh", "auth", "token").Output()
	if token := strings.TrimSpace(string(out)); err == nil && token != "" {
		return token, nil
	}
	return "", errors.New("no GitHub token: set GITHUB_TOKEN or GH_TOKEN, or log in with `gh auth login`")
}

func newGitHubClient(token string) *githubClient {
	return &githubClient{token: token, http: &http.Client{}}
}

func (c *githubClient) do(method, endpoint string, body io.Reader, size int64, contentType string, out any) error {
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.ContentLength = size
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "gh-release-split")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var payload struct {
			Message string `json:"message"`
			Errors  []struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"errors"`
		}
		msg := strings.TrimSpace(string(data))
		if json.Unmarshal(data, &payload) == nil && payload.Message != "" {
			msg = payload.Message
			for _, e := range payload.Errors {
				msg += "; " + strings.TrimSpace(e.Code+" "+e.Message)
			}
		}
		return &apiError{Status: resp.StatusCode, Message: msg}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (c *githubClient) doJSON(method, endpoint string, in, out any) error {
	if in == nil {
		return c.do(method, endpoint, nil, 0, "", out)
	}
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return c.do(method, endpoint, bytes.NewReader(data), int64(len(data)), "application/json", out)
}

func repoURL(r RepoRef, format string, args ...any) string {
	return fmt.Sprintf("%s/repos/%s/%s", apiBase, url.PathEscape(r.Owner), url.PathEscape(r.Name)) + fmt.Sprintf(format, args...)
}

func (c *githubClient) releaseByTag(r RepoRef, tag string) (*release, error) {
	var rel release
	err := c.doJSON(http.MethodGet, repoURL(r, "/releases/tags/%s", url.PathEscape(tag)), nil, &rel)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rel, nil
}

func (c *githubClient) latestRelease(r RepoRef) (*release, error) {
	var rel release
	err := c.doJSON(http.MethodGet, repoURL(r, "/releases/latest"), nil, &rel)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rel, nil
}

func (c *githubClient) createRelease(r RepoRef, tag string) (*release, error) {
	var rel release
	err := c.doJSON(http.MethodPost, repoURL(r, "/releases"), map[string]any{"tag_name": tag, "name": tag}, &rel)
	if err != nil {
		return nil, err
	}
	return &rel, nil
}

func (c *githubClient) release(r RepoRef, id int64) (*release, error) {
	var rel release
	if err := c.doJSON(http.MethodGet, repoURL(r, "/releases/%d", id), nil, &rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

func (c *githubClient) deleteAsset(r RepoRef, id int64) error {
	return c.doJSON(http.MethodDelete, repoURL(r, "/releases/assets/%d", id), nil, nil)
}

func (c *githubClient) uploadAsset(rel *release, name string, body io.Reader, size int64) (*asset, error) {
	base, _, _ := strings.Cut(rel.UploadURL, "{")
	var uploaded asset
	err := c.do(http.MethodPost, base+"?name="+url.QueryEscape(name), body, size, "application/octet-stream", &uploaded)
	if err != nil {
		return nil, err
	}
	return &uploaded, nil
}
