package core

import (
	"bytes"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteNumber(t *testing.T) {
	cases := []struct {
		value uint64
		want  []byte
	}{
		{0, []byte{0x00}},
		{0x7F, []byte{0x7F}},
		{0x80, []byte{0x80, 0x80}},
		{0x3FFF, []byte{0xBF, 0xFF}},
		{0x4000, []byte{0xC0, 0x00, 0x40}},
		{3 << 30, []byte{0xF0, 0x00, 0x00, 0x00, 0xC0}},
		{1<<64 - 1, []byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}},
	}
	for _, c := range cases {
		var b bytes.Buffer
		writeNumber(&b, c.value)
		if !bytes.Equal(b.Bytes(), c.want) {
			t.Errorf("writeNumber(%#x) = % x, want % x", c.value, b.Bytes(), c.want)
		}
	}
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"2000MiB": 2000 << 20,
		"1900M":   1900 << 20,
		"1.5G":    3 << 29,
		"64k":     64 << 10,
		"12345":   12345,
		"10 MB":   10 << 20,
	}
	for in, want := range cases {
		got, err := ParseSize(in)
		if err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "0", "-5M", "1X"} {
		if _, err := ParseSize(in); err == nil {
			t.Errorf("ParseSize(%q) succeeded, want error", in)
		}
	}
}

func TestParseRepo(t *testing.T) {
	want := RepoRef{Owner: "des1roer", Name: "free-launcher"}
	for _, in := range []string{
		"des1roer/free-launcher",
		"https://github.com/des1roer/free-launcher",
		"https://github.com/des1roer/free-launcher/",
		"https://github.com/des1roer/free-launcher.git",
		"git@github.com:des1roer/free-launcher.git",
		"https://github.com/des1roer/free-launcher/releases/tag/1.0.0",
	} {
		got, err := ParseRepo(in)
		if err != nil || got != want {
			t.Errorf("ParseRepo(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "free-launcher", "https://gitlab.com/a/b"} {
		if _, err := ParseRepo(in); err == nil {
			t.Errorf("ParseRepo(%q) succeeded, want error", in)
		}
	}
}

func TestPlanKeepsSmallFileAsIs(t *testing.T) {
	path := writeRandomFile(t, "game.apk", 1000)
	p := planFor(t, path, options{partSize: 1000})
	if len(p.parts) != 1 || p.parts[0].name != "game.apk" || p.parts[0].size != 1000 {
		t.Fatalf("parts = %+v", p.parts)
	}
}

func TestPlanSplitsBigFile(t *testing.T) {
	path := writeRandomFile(t, "game.apk", 250_000)
	p := planFor(t, path, options{partSize: 100_000})
	want := []string{"game.apk.7z.001", "game.apk.7z.002", "game.apk.7z.003"}
	if len(p.parts) != len(want) {
		t.Fatalf("parts = %+v", p.parts)
	}
	var sum int64
	for i, pt := range p.parts {
		if pt.name != want[i] || pt.offset != sum || pt.size > 100_000 {
			t.Errorf("part %d = %+v", i, pt)
		}
		sum += pt.size
	}
	if sum != p.total {
		t.Errorf("parts cover %d bytes, archive has %d", sum, p.total)
	}
}

func TestPackedSingleVolumeIsNamed7z(t *testing.T) {
	path := writeRandomFile(t, "game.apk", 1000)
	p := planFor(t, path, options{partSize: 1 << 20, pack: true})
	if len(p.parts) != 1 || p.parts[0].name != "game.apk.7z" {
		t.Fatalf("parts = %+v", p.parts)
	}
}

func TestVolumesExtractWith7Zip(t *testing.T) {
	sevenZip := find7Zip()
	if sevenZip == "" {
		t.Skip("7-Zip not found")
	}
	src := writeRandomFile(t, "Игра game.apk", 300_000)
	p := planFor(t, src, options{partSize: 64 << 10})
	if len(p.parts) < 2 {
		t.Fatalf("want several volumes, got %+v", p.parts)
	}
	parts := t.TempDir()
	if err := writeParts(p, parts, func(string, ...any) {}, nil); err != nil {
		t.Fatal(err)
	}

	first := filepath.Join(parts, p.parts[0].name)
	if out, err := exec.Command(sevenZip, "t", first).CombinedOutput(); err != nil {
		t.Fatalf("7z t: %v\n%s", err, out)
	}
	extracted := t.TempDir()
	if out, err := exec.Command(sevenZip, "x", "-o"+extracted, first).CombinedOutput(); err != nil {
		t.Fatalf("7z x: %v\n%s", err, out)
	}
	want, _ := os.ReadFile(src)
	got, err := os.ReadFile(filepath.Join(extracted, "Игра game.apk"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("extracted file differs from the source")
	}
}

func find7Zip() string {
	for _, name := range []string{"7z", "7zz", "7za"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	for _, path := range []string{`C:\Program Files\7-Zip\7z.exe`, `C:\Program Files (x86)\7-Zip\7z.exe`} {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

func writeRandomFile(t *testing.T, name string, size int) string {
	t.Helper()
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	mtime := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	return path
}

func planFor(t *testing.T, path string, opts options) *plan {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if opts.name == "" {
		opts.name = filepath.Base(path)
	}
	p, err := makePlan(file, info, opts, func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	return p
}
