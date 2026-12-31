package core

import (
	"fmt"
	"io"
	"strings"
	"time"
)

func uploadParts(p *plan, repo RepoRef, opts options, logf Logf, progress ProgressFunc) error {
	token, err := githubToken()
	if err != nil {
		return err
	}
	client := newGitHubClient(token)

	rel, err := resolveRelease(client, repo, opts.tag, logf)
	if err != nil {
		return err
	}
	logf("release %s: %s", rel.TagName, rel.HTMLURL)

	names := make(map[string]bool, len(p.parts))
	for _, pt := range p.parts {
		names[pt.name] = true
	}
	var conflicts []asset
	for _, a := range rel.Assets {
		if names[a.Name] {
			conflicts = append(conflicts, a)
		}
	}
	if len(conflicts) > 0 && !opts.replace {
		list := make([]string, len(conflicts))
		for i, a := range conflicts {
			list[i] = a.Name
		}
		return fmt.Errorf("release %s already has %s; pass -replace to overwrite", rel.TagName, strings.Join(list, ", "))
	}
	for _, a := range conflicts {
		logf("deleting old asset %s", a.Name)
		if err := client.deleteAsset(repo, a.ID); err != nil {
			return err
		}
	}

	for i, pt := range p.parts {
		if err := uploadPart(client, repo, rel, p, pt, i, logf, progress); err != nil {
			return fmt.Errorf("upload %s: %w", pt.name, err)
		}
	}
	logf("done: %d asset(s), %s, %s", len(p.parts), HumanSize(p.total), rel.HTMLURL)
	return nil
}

func resolveRelease(client *githubClient, repo RepoRef, tag string, logf Logf) (*release, error) {
	if tag == "" {
		rel, err := client.latestRelease(repo)
		if err != nil {
			return nil, err
		}
		if rel == nil {
			return nil, fmt.Errorf("%s/%s has no published releases; pass a tag to create one", repo.Owner, repo.Name)
		}
		return rel, nil
	}
	rel, err := client.releaseByTag(repo, tag)
	if err != nil || rel != nil {
		return rel, err
	}
	logf("creating release %s", tag)
	return client.createRelease(repo, tag)
}

func uploadPart(client *githubClient, repo RepoRef, rel *release, p *plan, pt part, index int, logf Logf, progress ProgressFunc) error {
	label := labelFor(index, len(p.parts), pt.name)
	for attempt := 1; ; attempt++ {
		body := newProgress(io.NewSectionReader(p.source, pt.offset, pt.size), pt.size, label, progress)
		uploaded, err := client.uploadAsset(rel, pt.name, body, pt.size)
		if err == nil {
			if uploaded.Size != 0 && uploaded.Size != pt.size {
				return fmt.Errorf("GitHub stored %d bytes, expected %d", uploaded.Size, pt.size)
			}
			logf("%s  %s  ok", label, HumanSize(pt.size))
			return nil
		}
		if attempt == uploadAttempts || !retryable(err) {
			return err
		}
		logf("%s: %v; retrying (%d/%d)", label, err, attempt+1, uploadAttempts)
		time.Sleep(time.Duration(attempt) * 5 * time.Second)
		if err := removeAsset(client, repo, rel.ID, pt.name); err != nil {
			return err
		}
	}
}

func removeAsset(client *githubClient, repo RepoRef, releaseID int64, name string) error {
	fresh, err := client.release(repo, releaseID)
	if err != nil {
		return err
	}
	for _, a := range fresh.Assets {
		if a.Name == name {
			return client.deleteAsset(repo, a.ID)
		}
	}
	return nil
}
