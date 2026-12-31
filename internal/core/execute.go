package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func trimQuotes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// Execute runs one split/upload operation described by req, reporting status
// lines through logf and per-part transfer progress through progress. Either
// may be nil.
func Execute(req Request, logf Logf, progress ProgressFunc) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	req.SourcePath = trimQuotes(req.SourcePath)
	req.OutDir = trimQuotes(req.OutDir)
	req.RepoSlug = trimQuotes(req.RepoSlug)
	req.Tag = strings.TrimSpace(req.Tag)
	req.PartSize = strings.TrimSpace(req.PartSize)
	req.Name = trimQuotes(req.Name)

	if req.OutDir != "" && req.RepoSlug != "" {
		return fmt.Errorf("specify either a repository or an output directory, not both")
	}
	if req.OutDir == "" && req.RepoSlug == "" {
		return fmt.Errorf("either a repository or an output directory is required")
	}
	if req.SourcePath == "" {
		return fmt.Errorf("a source file is required")
	}

	partSizeStr := req.PartSize
	if partSizeStr == "" {
		partSizeStr = DefaultPartSize
	}
	partSize, err := ParseSize(partSizeStr)
	if err != nil {
		return err
	}
	if partSize > MaxAssetSize {
		return fmt.Errorf("part size %s is over the GitHub limit of 2 GiB - 1 byte", partSizeStr)
	}

	file, err := os.Open(req.SourcePath)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", req.SourcePath)
	}
	if info.Size() == 0 {
		return fmt.Errorf("%s is empty", req.SourcePath)
	}

	name := req.Name
	if name == "" {
		name = filepath.Base(req.SourcePath)
	}

	opts := options{
		tag:      req.Tag,
		partSize: partSize,
		outDir:   req.OutDir,
		replace:  req.Replace,
		pack:     req.Pack,
		name:     name,
	}

	p, err := makePlan(file, info, opts, logf)
	if err != nil {
		return err
	}

	if req.OutDir != "" {
		return writeParts(p, req.OutDir, logf, progress)
	}
	repo, err := ParseRepo(req.RepoSlug)
	if err != nil {
		return err
	}
	return uploadParts(p, repo, opts, logf, progress)
}
