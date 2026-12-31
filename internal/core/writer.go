package core

import (
	"io"
	"os"
	"path/filepath"
)

func writeParts(p *plan, dir string, logf Logf, progress ProgressFunc) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for i, pt := range p.parts {
		path := filepath.Join(dir, pt.name)
		if err := writePart(p, pt, path, i, progress); err != nil {
			return err
		}
		logf("[%d/%d] %s  %s", i+1, len(p.parts), path, HumanSize(pt.size))
	}
	return nil
}

func writePart(p *plan, pt part, path string, index int, progress ProgressFunc) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	label := labelFor(index, len(p.parts), pt.name)
	reader := newProgress(io.NewSectionReader(p.source, pt.offset, pt.size), pt.size, label, progress)
	if _, err := io.Copy(out, reader); err != nil {
		out.Close()
		os.Remove(path)
		return err
	}
	return out.Close()
}
