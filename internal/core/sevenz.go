package core

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"time"
	"unicode/utf16"
)

const signatureHeaderSize = 32

var signature = []byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C}

const (
	idEnd              = 0x00
	idHeader           = 0x01
	idMainStreamsInfo  = 0x04
	idFilesInfo        = 0x05
	idPackInfo         = 0x06
	idUnpackInfo       = 0x07
	idSubStreamsInfo   = 0x08
	idSize             = 0x09
	idCRC              = 0x0A
	idFolder           = 0x0B
	idCodersUnpackSize = 0x0C
	idName             = 0x11
	idMTime            = 0x14
)

var copyCoder = []byte{0x01, 0x00}

const filetimeUnixEpoch = 116444736000000000

type storedArchive struct {
	head []byte
	data io.ReaderAt
	size int64
	tail []byte
}

func newStoredArchive(data io.ReaderAt, size int64, name string, crc uint32, mtime time.Time) *storedArchive {
	tail := encodeHeader(size, name, crc, mtime)
	head := make([]byte, signatureHeaderSize)
	copy(head, signature)
	head[6], head[7] = 0, 4
	binary.LittleEndian.PutUint64(head[12:], uint64(size))
	binary.LittleEndian.PutUint64(head[20:], uint64(len(tail)))
	binary.LittleEndian.PutUint32(head[28:], crc32.ChecksumIEEE(tail))
	binary.LittleEndian.PutUint32(head[8:], crc32.ChecksumIEEE(head[12:32]))
	return &storedArchive{head: head, data: data, size: size, tail: tail}
}

func (a *storedArchive) Size() int64 {
	return int64(len(a.head)) + a.size + int64(len(a.tail))
}

func (a *storedArchive) ReadAt(p []byte, off int64) (int, error) {
	headLen := int64(len(a.head))
	n := 0
	for len(p) > 0 {
		if off >= a.Size() {
			return n, io.EOF
		}
		var m int
		switch {
		case off < headLen:
			m = copy(p, a.head[off:])
		case off < headLen+a.size:
			rel := off - headLen
			chunk := p
			if rest := a.size - rel; int64(len(chunk)) > rest {
				chunk = chunk[:rest]
			}
			var err error
			m, err = a.data.ReadAt(chunk, rel)
			if m < len(chunk) {
				if err == nil || err == io.EOF {
					err = io.ErrUnexpectedEOF
				}
				return n + m, err
			}
		default:
			m = copy(p, a.tail[off-headLen-a.size:])
		}
		n += m
		off += int64(m)
		p = p[m:]
	}
	return n, nil
}

func encodeHeader(size int64, name string, crc uint32, mtime time.Time) []byte {
	var b bytes.Buffer
	b.WriteByte(idHeader)

	b.WriteByte(idMainStreamsInfo)
	b.WriteByte(idPackInfo)
	writeNumber(&b, 0)
	writeNumber(&b, 1)
	b.WriteByte(idSize)
	writeNumber(&b, uint64(size))
	b.WriteByte(idEnd)

	b.WriteByte(idUnpackInfo)
	b.WriteByte(idFolder)
	writeNumber(&b, 1)
	b.WriteByte(0)
	writeNumber(&b, 1)
	b.Write(copyCoder)
	b.WriteByte(idCodersUnpackSize)
	writeNumber(&b, uint64(size))
	b.WriteByte(idEnd)

	b.WriteByte(idSubStreamsInfo)
	b.WriteByte(idCRC)
	b.WriteByte(1)
	_ = binary.Write(&b, binary.LittleEndian, crc)
	b.WriteByte(idEnd)
	b.WriteByte(idEnd)

	b.WriteByte(idFilesInfo)
	writeNumber(&b, 1)

	nameBytes := utf16le(name)
	b.WriteByte(idName)
	writeNumber(&b, uint64(1+len(nameBytes)))
	b.WriteByte(0)
	b.Write(nameBytes)

	b.WriteByte(idMTime)
	writeNumber(&b, 1+1+8)
	b.WriteByte(1)
	b.WriteByte(0)
	_ = binary.Write(&b, binary.LittleEndian, uint64(mtime.UnixNano()/100+filetimeUnixEpoch))

	b.WriteByte(idEnd)
	b.WriteByte(idEnd)
	return b.Bytes()
}

func writeNumber(b *bytes.Buffer, value uint64) {
	first := byte(0)
	mask := byte(0x80)
	i := 0
	for ; i < 8; i++ {
		if value < uint64(1)<<(7*(i+1)) {
			first |= byte(value >> (8 * i))
			break
		}
		first |= mask
		mask >>= 1
	}
	b.WriteByte(first)
	for ; i > 0; i-- {
		b.WriteByte(byte(value))
		value >>= 8
	}
}

func utf16le(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 0, 2*len(units)+2)
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return append(out, 0, 0)
}
