package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrimQuotes(t *testing.T) {
	cases := map[string]string{
		`"E:\tor\Wrong Turn\movie.mkv"`: `E:\tor\Wrong Turn\movie.mkv`,
		`  "E:\tor\movie.mkv"  `:        `E:\tor\movie.mkv`,
		`E:\tor\movie.mkv`:              `E:\tor\movie.mkv`,
		`"`:                             `"`,
		`""`:                            ``,
		`"E:\tor\a "quoted" name.mkv"`:  `E:\tor\a "quoted" name.mkv`,
		`E:\tor\movie.mkv"`:             `E:\tor\movie.mkv"`,
	}
	for in, want := range cases {
		if got := trimQuotes(in); got != want {
			t.Errorf("trimQuotes(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExecuteAcceptsQuotedPaths(t *testing.T) {
	src := writeRandomFile(t, "movie.mkv", 1000)
	out := filepath.Join(t.TempDir(), "out")
	err := Execute(Request{SourcePath: `"` + src + `"`, OutDir: ` "` + out + `" `}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "movie.mkv")); err != nil {
		t.Fatal(err)
	}
}

func TestExecuteRejectsMissingDestination(t *testing.T) {
	err := Execute(Request{SourcePath: "whatever"}, nil, nil)
	if err == nil {
		t.Fatal("want error when neither RepoSlug nor OutDir is set")
	}
}

func TestExecuteRejectsBothDestinations(t *testing.T) {
	err := Execute(Request{SourcePath: "whatever", RepoSlug: "a/b", OutDir: "out"}, nil, nil)
	if err == nil {
		t.Fatal("want error when both RepoSlug and OutDir are set")
	}
}

func TestExecuteRejectsMissingSource(t *testing.T) {
	err := Execute(Request{RepoSlug: "a/b"}, nil, nil)
	if err == nil {
		t.Fatal("want error when SourcePath is empty")
	}
}

func TestExecuteRejectsOversizedPart(t *testing.T) {
	err := Execute(Request{SourcePath: "whatever", RepoSlug: "a/b", PartSize: "3GiB"}, nil, nil)
	if err == nil {
		t.Fatal("want error when part size is over the GitHub limit")
	}
}
