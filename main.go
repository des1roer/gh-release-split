package main

import (
	"errors"
	"flag"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxAssetSize    = 2<<30 - 1
	defaultPartSize = "2000MiB"
	uploadAttempts  = 3
)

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

type repoRef struct {
	owner string
	name  string
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage(fs *flag.FlagSet) func() {
	return func() {
		fmt.Fprintf(fs.Output(), `Usage: gh-release-split [flags] <file> <owner/repo | GitHub URL>
       gh-release-split [flags] -o <dir> <file>

Uploads a file to a GitHub release. A file that fits into one release asset
(under 2 GiB) is uploaded as is; a bigger one is stored in a 7z archive split
into <name>.7z.001, <name>.7z.002, ... volumes, each under the asset limit.

Flags:
`)
		fs.PrintDefaults()
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("gh-release-split", flag.ContinueOnError)
	fs.Usage = usage(fs)
	var opts options
	var partSize string
	fs.StringVar(&opts.tag, "tag", "", "release tag; the release is created if it does not exist (default: the latest release)")
	fs.StringVar(&partSize, "part-size", defaultPartSize, "maximum size of one asset, e.g. 1900M, 1.5G, 2000MiB (at most 2 GiB - 1 byte)")
	fs.StringVar(&opts.outDir, "o", "", "write the assets into this directory instead of uploading them")
	fs.BoolVar(&opts.replace, "replace", false, "delete release assets that have the same names before uploading")
	fs.BoolVar(&opts.pack, "pack", false, "pack into 7z even if the file fits into one asset")
	fs.StringVar(&opts.name, "name", "", "asset base name (default: the file name)")

	positional, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if opts.partSize, err = parseSize(partSize); err != nil {
		return err
	}
	if opts.partSize > maxAssetSize {
		return fmt.Errorf("-part-size %s is over the GitHub limit of 2 GiB - 1 byte", partSize)
	}

	wantArgs := 2
	if opts.outDir != "" {
		wantArgs = 1
	}
	if len(positional) != wantArgs {
		fs.Usage()
		return fmt.Errorf("expected %d argument(s), got %d", wantArgs, len(positional))
	}

	file, err := os.Open(positional[0])
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", positional[0])
	}
	if info.Size() == 0 {
		return fmt.Errorf("%s is empty", positional[0])
	}
	if opts.name == "" {
		opts.name = filepath.Base(positional[0])
	}

	p, err := makePlan(file, info, opts)
	if err != nil {
		return err
	}

	if opts.outDir != "" {
		return writeParts(p, opts.outDir)
	}
	repo, err := parseRepo(positional[1])
	if err != nil {
		return err
	}
	return uploadParts(p, repo, opts)
}

func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

var sizePattern = regexp.MustCompile(`(?i)^\s*([0-9]+(?:\.[0-9]+)?)\s*([kmgt]?)(?:i?b)?\s*$`)

func parseSize(s string) (int64, error) {
	m := sizePattern.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("bad size %q", s)
	}
	value, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, fmt.Errorf("bad size %q", s)
	}
	shift := map[string]uint{"": 0, "k": 10, "m": 20, "g": 30, "t": 40}[strings.ToLower(m[2])]
	bytes := int64(value * float64(int64(1)<<shift))
	if bytes <= 0 {
		return 0, fmt.Errorf("size %q must be positive", s)
	}
	return bytes, nil
}

var (
	repoSlug = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)$`)
	repoURLs = regexp.MustCompile(`^(?:https?://(?:www\.)?github\.com/|git@github\.com:|ssh://git@github\.com/)([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?(?:[?#].*)?$`)
)

func parseRepo(s string) (repoRef, error) {
	s = strings.TrimSpace(s)
	if m := repoSlug.FindStringSubmatch(s); m != nil {
		return repoRef{owner: m[1], name: strings.TrimSuffix(m[2], ".git")}, nil
	}
	if m := repoURLs.FindStringSubmatch(s); m != nil {
		return repoRef{owner: m[1], name: m[2]}, nil
	}
	if strings.HasPrefix(s, "https://github.com/") || strings.HasPrefix(s, "http://github.com/") {
		segments := strings.Split(strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://"), "/")
		if len(segments) >= 3 && segments[1] != "" && segments[2] != "" {
			return repoRef{owner: segments[1], name: strings.TrimSuffix(segments[2], ".git")}, nil
		}
	}
	return repoRef{}, fmt.Errorf("cannot parse GitHub repository %q: use owner/repo or https://github.com/owner/repo", s)
}

func makePlan(file *os.File, info os.FileInfo, opts options) (*plan, error) {
	if !opts.pack && info.Size() <= opts.partSize {
		return &plan{
			source: file,
			total:  info.Size(),
			parts:  []part{{name: opts.name, offset: 0, size: info.Size()}},
		}, nil
	}

	fmt.Fprintf(os.Stderr, "checksumming %s (%s)...\n", info.Name(), humanSize(info.Size()))
	crc, err := fileCRC(file, info.Size())
	if err != nil {
		return nil, err
	}
	archive := newStoredArchive(file, info.Size(), opts.name, crc, info.ModTime())
	total := archive.Size()
	if total <= opts.partSize {
		return &plan{source: archive, total: total, parts: []part{{name: opts.name + ".7z", size: total}}}, nil
	}

	var parts []part
	for offset, index := int64(0), 1; offset < total; offset, index = offset+opts.partSize, index+1 {
		parts = append(parts, part{
			name:   fmt.Sprintf("%s.7z.%03d", opts.name, index),
			offset: offset,
			size:   min(opts.partSize, total-offset),
		})
	}
	return &plan{source: archive, total: total, parts: parts}, nil
}

func fileCRC(file *os.File, size int64) (uint32, error) {
	hash := crc32.NewIEEE()
	if _, err := io.Copy(hash, io.NewSectionReader(file, 0, size)); err != nil {
		return 0, err
	}
	return hash.Sum32(), nil
}

func writeParts(p *plan, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for i, pt := range p.parts {
		path := filepath.Join(dir, pt.name)
		if err := writePart(p, pt, path, i); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "\r%-60s\r[%d/%d] %s  %s\n", "", i+1, len(p.parts), path, humanSize(pt.size))
	}
	return nil
}

func writePart(p *plan, pt part, path string, index int) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	progress := newProgress(io.NewSectionReader(p.source, pt.offset, pt.size), pt.size, fmt.Sprintf("[%d/%d] %s", index+1, len(p.parts), pt.name))
	if _, err := io.Copy(out, progress); err != nil {
		out.Close()
		os.Remove(path)
		return err
	}
	return out.Close()
}

func uploadParts(p *plan, repo repoRef, opts options) error {
	token, err := githubToken()
	if err != nil {
		return err
	}
	client := newGitHubClient(token)

	rel, err := resolveRelease(client, repo, opts.tag)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "release %s: %s\n", rel.TagName, rel.HTMLURL)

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
		fmt.Fprintf(os.Stderr, "deleting old asset %s\n", a.Name)
		if err := client.deleteAsset(repo, a.ID); err != nil {
			return err
		}
	}

	for i, pt := range p.parts {
		if err := uploadPart(client, repo, rel, p, pt, i); err != nil {
			return fmt.Errorf("upload %s: %w", pt.name, err)
		}
	}
	fmt.Fprintf(os.Stderr, "done: %d asset(s), %s, %s\n", len(p.parts), humanSize(p.total), rel.HTMLURL)
	return nil
}

func resolveRelease(client *githubClient, repo repoRef, tag string) (*release, error) {
	if tag == "" {
		rel, err := client.latestRelease(repo)
		if err != nil {
			return nil, err
		}
		if rel == nil {
			return nil, fmt.Errorf("%s/%s has no published releases; pass -tag to create one", repo.owner, repo.name)
		}
		return rel, nil
	}
	rel, err := client.releaseByTag(repo, tag)
	if err != nil || rel != nil {
		return rel, err
	}
	fmt.Fprintf(os.Stderr, "creating release %s\n", tag)
	return client.createRelease(repo, tag)
}

func uploadPart(client *githubClient, repo repoRef, rel *release, p *plan, pt part, index int) error {
	label := fmt.Sprintf("[%d/%d] %s", index+1, len(p.parts), pt.name)
	for attempt := 1; ; attempt++ {
		body := newProgress(io.NewSectionReader(p.source, pt.offset, pt.size), pt.size, label)
		uploaded, err := client.uploadAsset(rel, pt.name, body, pt.size)
		if err == nil {
			if uploaded.Size != 0 && uploaded.Size != pt.size {
				return fmt.Errorf("GitHub stored %d bytes, expected %d", uploaded.Size, pt.size)
			}
			fmt.Fprintf(os.Stderr, "\r%-70s\r%s  %s  ok\n", "", label, humanSize(pt.size))
			return nil
		}
		fmt.Fprintln(os.Stderr)
		if attempt == uploadAttempts || !retryable(err) {
			return err
		}
		fmt.Fprintf(os.Stderr, "%s: %v; retrying (%d/%d)\n", label, err, attempt+1, uploadAttempts)
		time.Sleep(time.Duration(attempt) * 5 * time.Second)
		if err := removeAsset(client, repo, rel.ID, pt.name); err != nil {
			return err
		}
	}
}

func removeAsset(client *githubClient, repo repoRef, releaseID int64, name string) error {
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

type progressReader struct {
	r       io.Reader
	total   int64
	done    int64
	label   string
	shown   int
	started time.Time
}

func newProgress(r io.Reader, total int64, label string) *progressReader {
	return &progressReader{r: r, total: total, label: label, shown: -1, started: time.Now()}
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	if percent := int(p.done * 100 / p.total); percent != p.shown {
		p.shown = percent
		speed := ""
		if elapsed := time.Since(p.started).Seconds(); elapsed > 1 {
			speed = fmt.Sprintf("  %s/s", humanSize(int64(float64(p.done)/elapsed)))
		}
		fmt.Fprintf(os.Stderr, "\r%s  %3d%%  %s / %s%s   ", p.label, percent, humanSize(p.done), humanSize(p.total), speed)
	}
	return n, err
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	value, exp := float64(n)/unit, 0
	for value >= unit && exp < 3 {
		value /= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", value, "KMGT"[exp])
}
