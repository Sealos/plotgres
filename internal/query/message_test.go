package query

import (
	"bytes"
	"io"
	"testing"
	"testing/iotest"

	"github.com/jackc/pgx/v5/pgproto3"
)

func TestMessageTracker(t *testing.T) {
	var stream []byte
	for _, message := range []pgproto3.BackendMessage{
		&pgproto3.BindComplete{},
		&pgproto3.DataRow{Values: [][]byte{make([]byte, 5000)}},
		&pgproto3.ErrorResponse{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "22P02"},
	} {
		var err error
		if stream, err = message.Encode(stream); err != nil {
			t.Fatal(err)
		}
	}
	for name, source := range map[string]func(io.Reader) io.Reader{"at once": func(r io.Reader) io.Reader { return r }, "in bytes": iotest.OneByteReader} {
		tracker := &messageTracker{source: source(bytes.NewReader(stream))}
		if _, err := io.ReadFull(tracker, make([]byte, 100)); err != nil {
			t.Fatal(err)
		}
		if tracker.kind() != 'D' || tracker.sqlState() != "" {
			t.Errorf("%s: kind %q within the row", name, tracker.kind())
		}
		if _, err := io.ReadAll(tracker); err != nil {
			t.Fatal(err)
		}
		if tracker.kind() != 'E' || tracker.sqlState() != "22P02" {
			t.Errorf("%s: kind %q, state %q at the end", name, tracker.kind(), tracker.sqlState())
		}
	}
}
