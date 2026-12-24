package server

import (
	"compress/flate"
	"encoding/binary"
	"hash/crc32"
	"io"
	"sync"
)

// compressors are kept, because each has 0.8 MB of tables.
var compressors = sync.Pool{New: func() any {
	w, _ := flate.NewWriter(nil, flate.BestSpeed) // The level is valid.
	return w
}}

// gzipWriter is a gzip.Writer that takes one of the compressors only when an answer has become long enough for it. Most
// queries wait before they have a row, and many have only a few. What comes before that is in the stream as it is.
type gzipWriter struct {
	w          io.Writer
	begun      bool
	size       uint32 // of the plain answer, modulo 2^32
	checksum   uint32
	compressor *flate.Writer
}

func (g *gzipWriter) begin() error {
	if g.begun {
		return nil
	}
	g.begun = true
	extra := padding()
	// By RFC 1952: gzip, deflate, with an extra field, of no time, compressed quickly, on an unknown system.
	header := binary.LittleEndian.AppendUint16([]byte{0x1f, 0x8b, 8, 4, 0, 0, 0, 0, 4, 255}, uint16(len(extra))) //nolint:gosec // It has at most 259 bytes.
	_, err := g.w.Write(append(header, extra...))
	return err
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if err := g.begin(); err != nil {
		return 0, err
	}
	if g.compressor == nil && uint64(g.size)+uint64(len(p)) >= leastCompressed {
		g.compressor = compressors.Get().(*flate.Writer)
		g.compressor.Reset(g.w) // A block that is stored ends with a whole byte, so another writer can go on.
	}
	g.size += uint32(len(p)) //nolint:gosec // The format has only the rest.
	g.checksum = crc32.Update(g.checksum, crc32.IEEETable, p)
	switch {
	case g.compressor != nil:
		return g.compressor.Write(p)
	case len(p) == 0:
		return 0, nil
	}
	if _, err := g.w.Write(append(storedBlock(false, len(p)), p...)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// storedBlock begins a block of deflate that is not compressed, by RFC 1951.
func storedBlock(isLast bool, size int) []byte {
	block := make([]byte, 5, 5+size)
	if isLast {
		block[0] = 1
	}
	binary.LittleEndian.PutUint16(block[1:], uint16(size))  //nolint:gosec // Only what is shorter than leastCompressed is stored.
	binary.LittleEndian.PutUint16(block[3:], ^uint16(size)) //nolint:gosec // The same.
	return block
}

// Flush makes all that was written readable for the client.
func (g *gzipWriter) Flush() error {
	if g.compressor != nil {
		return g.compressor.Flush()
	}
	if err := g.begin(); err != nil || g.size == 0 {
		return err
	}
	// Some clients, such as those in Go, give away what they have only when they see an empty block.
	_, err := g.w.Write(storedBlock(false, 0))
	return err
}

// Close ends the stream.
func (g *gzipWriter) Close() error {
	err := g.begin()
	if err == nil && g.compressor != nil {
		err = g.compressor.Close()
	} else if err == nil {
		_, err = g.w.Write(storedBlock(true, 0))
	}
	if err != nil {
		return err
	}
	_, err = g.w.Write(binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, g.checksum), g.size))
	return err
}

// release gives the compressor back. Nothing can be written afterwards.
func (g *gzipWriter) release() {
	if g.compressor != nil {
		g.compressor.Reset(nil)
		compressors.Put(g.compressor)
		g.compressor = nil
	}
}
