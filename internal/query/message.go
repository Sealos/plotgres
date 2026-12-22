package query

import (
	"bytes"
	"encoding/binary"
	"io"
)

// messageTracker remembers the start of the protocol message being read. When a
// message is too long, pgconn does not say whether it was a row or an error.
type messageTracker struct {
	source io.Reader

	head      []byte // the type, the length and the first bytes of the body
	remaining int    // of the body
}

const (
	messageHeader = 5
	headSize      = 200 // reaches the SQLSTATE, which comes before the text
)

func (t *messageTracker) Read(p []byte) (int, error) {
	n, err := t.source.Read(p)
	t.track(p[:n])
	return n, err
}

func (t *messageTracker) track(data []byte) {
	for len(data) > 0 {
		if t.remaining == 0 && len(t.head) >= messageHeader {
			t.head = t.head[:0]
		}
		if missing := messageHeader - len(t.head); missing > 0 {
			taken := min(missing, len(data))
			t.head = append(t.head, data[:taken]...)
			data = data[taken:]
			if taken < missing {
				return
			}
			// The length includes itself.
			t.remaining = max(int(binary.BigEndian.Uint32(t.head[1:]))-4, 0)
			continue
		}
		taken := min(t.remaining, len(data))
		if free := headSize - len(t.head); free > 0 {
			t.head = append(t.head, data[:min(taken, free)]...)
		}
		t.remaining -= taken
		data = data[taken:]
	}
}

func (t *messageTracker) kind() byte {
	if len(t.head) == 0 {
		return 0
	}
	return t.head[0]
}

// sqlState returns the SQLSTATE of an error or notice, or nothing.
func (t *messageTracker) sqlState() string {
	if t.kind() != 'E' || len(t.head) < messageHeader {
		return ""
	}
	_, after, found := bytes.Cut(t.head[messageHeader:], []byte("\x00C"))
	if !found || len(after) < 6 || after[5] != 0 {
		return ""
	}
	return string(after[:5])
}
