package core

import (
	"io"
	"time"
)

const (
	// MaxAssetSize is the largest size GitHub accepts for one release asset.
	MaxAssetSize = 2<<30 - 1
	// DefaultPartSize is used when a request does not specify one.
	DefaultPartSize = "2000MiB"
	uploadAttempts  = 3
)

// Logf receives human-readable status lines (no trailing newline).
type Logf func(format string, args ...any)

// ProgressFunc is called as bytes of one part are transferred.
// elapsed is the time since the part started transferring.
type ProgressFunc func(label string, done, total int64, elapsed time.Duration)

// Request describes one split/upload operation.
type Request struct {
	SourcePath string // required: path to the file to upload or split
	RepoSlug   string // owner/repo or a GitHub URL; required unless OutDir is set
	OutDir     string // if set, write parts here instead of uploading; mutually exclusive with RepoSlug
	Tag        string // release tag; empty means the latest release
	PartSize   string // e.g. "1900M"; defaults to DefaultPartSize
	Replace    bool   // delete existing assets with the same names before uploading
	Pack       bool   // pack into 7z even if the file fits into one asset
	Name       string // asset base name; defaults to the source file name
}

// RepoRef is a parsed owner/repo pair.
type RepoRef struct {
	Owner string
	Name  string
}

type options struct {
	tag      string
	partSize int64
	outDir   string
	replace  bool
	pack     bool
	name     string
}

type part struct {
	name   string
	offset int64
	size   int64
}

type plan struct {
	source io.ReaderAt
	total  int64
	parts  []part
}
