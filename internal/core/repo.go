package core

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	repoSlug = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)$`)
	repoURLs = regexp.MustCompile(`^(?:https?://(?:www\.)?github\.com/|git@github\.com:|ssh://git@github\.com/)([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?(?:[?#].*)?$`)
)

// ParseRepo parses "owner/repo" or a GitHub URL into a RepoRef.
func ParseRepo(s string) (RepoRef, error) {
	s = strings.TrimSpace(s)
	if m := repoSlug.FindStringSubmatch(s); m != nil {
		return RepoRef{Owner: m[1], Name: strings.TrimSuffix(m[2], ".git")}, nil
	}
	if m := repoURLs.FindStringSubmatch(s); m != nil {
		return RepoRef{Owner: m[1], Name: m[2]}, nil
	}
	if strings.HasPrefix(s, "https://github.com/") || strings.HasPrefix(s, "http://github.com/") {
		segments := strings.Split(strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://"), "/")
		if len(segments) >= 3 && segments[1] != "" && segments[2] != "" {
			return RepoRef{Owner: segments[1], Name: strings.TrimSuffix(segments[2], ".git")}, nil
		}
	}
	return RepoRef{}, fmt.Errorf("cannot parse GitHub repository %q: use owner/repo or https://github.com/owner/repo", s)
}
