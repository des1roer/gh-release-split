package core

import (
	"fmt"
	"hash/crc32"
	"io"
	"os"
)

func makePlan(file *os.File, info os.FileInfo, opts options, logf Logf) (*plan, error) {
	if !opts.pack && info.Size() <= opts.partSize {
		return &plan{
			source: file,
			total:  info.Size(),
			parts:  []part{{name: opts.name, offset: 0, size: info.Size()}},
		}, nil
	}

	logf("checksumming %s (%s)...", info.Name(), HumanSize(info.Size()))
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
