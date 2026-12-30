package nodepipe

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// A frame has a kind, the number of the request that it is about, the length of its content, and the content.
// node/packages/core/src/program.ts writes and reads the same.
const (
	numberSize = 6
	headerSize = 1 + numberSize + 4

	// mostSettings and mostContent are the largest contents of the first frame and of the others that Node may send. It
	// sends a body in parts that are smaller, so that the limits of the server for bodies count before there is room for
	// all of it.
	mostSettings = 16 << 20
	mostContent  = 1 << 20
)

// What Node sends.
const (
	fromSettings = 's' // A settings as JSON. The first frame, and only once.
	fromRequest  = 'r' // A request as JSON.
	fromBody     = 'b' // The next part of a body, after toMore.
	fromBodyEnd  = 'e' // There is no other part.
	fromTaken    = 't' // The client took this many bytes.
	fromCancel   = 'c' // The client went away.
	fromSettle   = 'w' // Asks for toSettled.
	fromStop     = 'q' // The server should stop.
)

// What Node gets.
const (
	toHello   = 'p' // The program can run here. The first frame, before it does anything.
	toReady   = 'y' // It can do its work.
	toSettled = 'w' // Nothing goes on that an answer has left behind, such as an email.
	toMore    = 'm' // Asks for the next part of a body.
	toHead    = 'h' // An answerHead as JSON.
	toData    = 'd' // The next part of an answer.
	toEnd     = 'e' // The end of an answer. If there is content, it says why the answer is not complete.
)

type settings struct {
	Settings     [][2]string `json:"settings"`
	Certificates string      `json:"certificates"` // As PEM.
}

// request has text as Node has it: with a character for each byte.
type request struct {
	Method  string      `json:"method"`
	URL     string      `json:"url"`
	Headers [][2]string `json:"headers"`
	Length  int64       `json:"length"` // Of the body, which has to be asked for. If it is not known, -1.
}

type answerHead struct {
	Status  int         `json:"status"`
	Headers [][2]string `json:"headers"`
}

type frame struct {
	kind    byte
	number  uint64
	content []byte
}

func readFrame(from *bufio.Reader, most uint32) (frame, error) {
	var header [headerSize]byte
	if _, err := io.ReadFull(from, header[:]); err != nil {
		return frame{}, err
	}
	var number [8]byte
	copy(number[8-numberSize:], header[1:])
	size := binary.BigEndian.Uint32(header[1+numberSize:])
	if size > most {
		return frame{}, fmt.Errorf("a frame %q has %d bytes, and at most %d are allowed", header[0], size, most)
	}
	f := frame{kind: header[0], number: binary.BigEndian.Uint64(number[:]), content: make([]byte, size)}
	_, err := io.ReadFull(from, f.content)
	return f, err
}

// writer writes whole frames, also if several requests have something to say.
type writer struct {
	mu sync.Mutex
	to io.Writer
}

// inPlace writes a frame whose content is in buffer already, after room for the header.
func (w *writer) inPlace(kind byte, number uint64, buffer []byte) error {
	var all [8]byte
	binary.BigEndian.PutUint64(all[:], number)
	buffer[0] = kind
	copy(buffer[1:], all[8-numberSize:])
	binary.BigEndian.PutUint32(buffer[1+numberSize:], uint32(len(buffer)-headerSize)) //nolint:gosec // Nobody sends 4 GB at once.
	w.mu.Lock()
	defer w.mu.Unlock()
	_, err := w.to.Write(buffer)
	return err
}

func (w *writer) write(kind byte, number uint64, content []byte) error {
	if len(content) > mostSettings { // Nothing here is as large, and the length has room for only 4 GB.
		return fmt.Errorf("a frame %q has %d bytes, which is too much", kind, len(content))
	}
	return w.inPlace(kind, number, append(make([]byte, headerSize, headerSize+len(content)), content...))
}

func (w *writer) writeJSON(kind byte, number uint64, value any) error {
	content, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return w.write(kind, number, content)
}

// toBytes returns the bytes of a text with a character for each of them.
func toBytes(text string) string {
	if isASCII(text) {
		return text
	}
	data := make([]byte, 0, len(text))
	for _, character := range text {
		data = append(data, byte(character)) //nolint:gosec // Node has no others there.
	}
	return string(data)
}

// toCharacters is the reverse of toBytes.
func toCharacters(data string) string {
	if isASCII(data) {
		return data
	}
	characters := make([]rune, len(data))
	for i := range len(data) {
		characters[i] = rune(data[i])
	}
	return string(characters)
}

func isASCII(text string) bool {
	for i := range len(text) {
		if text[i] >= 0x80 {
			return false
		}
	}
	return true
}
