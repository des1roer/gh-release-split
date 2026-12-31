package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/des1roer/gh-release-split/internal/core"
)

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
	var req core.Request
	fs.StringVar(&req.Tag, "tag", "", "release tag; the release is created if it does not exist (default: the latest release)")
	fs.StringVar(&req.PartSize, "part-size", core.DefaultPartSize, "maximum size of one asset, e.g. 1900M, 1.5G, 2000MiB (at most 2 GiB - 1 byte)")
	fs.StringVar(&req.OutDir, "o", "", "write the assets into this directory instead of uploading them")
	fs.BoolVar(&req.Replace, "replace", false, "delete release assets that have the same names before uploading")
	fs.BoolVar(&req.Pack, "pack", false, "pack into 7z even if the file fits into one asset")
	fs.StringVar(&req.Name, "name", "", "asset base name (default: the file name)")

	positional, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	wantArgs := 2
	if req.OutDir != "" {
		wantArgs = 1
	}
	if len(positional) != wantArgs {
		fs.Usage()
		return fmt.Errorf("expected %d argument(s), got %d", wantArgs, len(positional))
	}
	req.SourcePath = positional[0]
	if wantArgs == 2 {
		req.RepoSlug = positional[1]
	}

	return core.Execute(req, cliLogf, cliProgress)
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

// cliLogf clears the in-progress progress line, then prints a status line.
func cliLogf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "\r%-80s\r"+format+"\n", append([]any{""}, args...)...)
}

func cliProgress(label string, done, total int64, elapsed time.Duration) {
	percent := int64(0)
	if total > 0 {
		percent = done * 100 / total
	}
	speed := ""
	if elapsed.Seconds() > 1 {
		speed = fmt.Sprintf("  %s/s", core.HumanSize(int64(float64(done)/elapsed.Seconds())))
	}
	fmt.Fprintf(os.Stderr, "\r%s  %3d%%  %s / %s%s   ", label, percent, core.HumanSize(done), core.HumanSize(total), speed)
}
