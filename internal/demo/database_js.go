package demo

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"syscall/js"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/Sealos/plotgres/internal/jshost"
)

const (
	protocolVersion3  = 3 << 16
	cancelRequestCode = 80877102
	idle              = 'I' // no transaction is open

	// cancelGrace is how long a query can go on after it was cancelled. Most end by
	// themselves, for example when only the row limit was reached.
	cancelGrace = 700 * time.Millisecond

	// turnLimit is how long somebody who connects waits while another connection has its
	// turn. After that the server is full, which says more than the time limit of Plotgres
	// for connecting.
	turnLimit = 7 * time.Second
)

// database is a PostgreSQL server for the rest of the program, in front of PGlite.
//
// PGlite has one session, so the connections take turns: each keeps it for a
// transaction, or for as long as it is open if exclusive is set. Then nothing of it is
// left for the next one, such as prepared statements.
//
// While PGlite works it notices nothing else. A query can therefore only be stopped by
// throwing PGlite away and starting it again.
type database struct {
	host      js.Value
	index     int
	exclusive bool
	version   string
	login     string // a statement that gives each turn the right role, or empty
	turn      chan struct{}

	mu       sync.Mutex
	last     uint32
	sessions map[uint32]*session
}

type session struct {
	*database
	id       uint32
	conn     net.Conn
	in       *bufio.Reader
	hasTurn  bool
	status   byte
	canceled chan struct{}
	cancel   func()
}

// serve listens for connections. It runs until the page closes.
func serve(d *database, address string) {
	d.sessions = make(map[uint32]*session)
	listener, err := net.Listen("tcp", address)
	if err != nil {
		panic(err)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				panic(err)
			}
			go d.accept(conn)
		}
	}()
}

func (d *database) accept(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	in := bufio.NewReader(conn)
	head := make([]byte, 8)
	if _, err := io.ReadFull(in, head); err != nil {
		return
	}
	rest := make([]byte, max(int(binary.BigEndian.Uint32(head))-len(head), 0))
	if _, err := io.ReadFull(in, rest); err != nil {
		return
	}
	switch code := binary.BigEndian.Uint32(head[4:]); {
	case code == cancelRequestCode && len(rest) >= 4:
		d.stop(binary.BigEndian.Uint32(rest))
	case code>>16 == protocolVersion3>>16:
		s := d.open(conn, in)
		defer s.close()
		if s.greet() == nil {
			_ = s.run()
		}
	}
}

func (d *database) open(conn net.Conn, in *bufio.Reader) *session {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.last++
	s := &session{database: d, id: d.last, conn: conn, in: in, status: idle, canceled: make(chan struct{})}
	s.cancel = sync.OnceFunc(func() { close(s.canceled) })
	d.sessions[s.id] = s
	return s
}

// stop is what a cancel request does.
func (d *database) stop(id uint32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if s := d.sessions[id]; s != nil {
		s.cancel()
	}
}

// isFree waits until no other connection has its turn, and reports whether that came in time.
func (d *database) isFree() bool {
	if d.exclusive {
		return true // The metadata has only one connection.
	}
	select {
	case d.turn <- struct{}{}:
		<-d.turn
		return true
	case <-time.After(turnLimit):
		return false
	}
}

// refuse answers somebody who connects with an error of PostgreSQL.
func (s *session) refuse(code, message string) error {
	refusal := &pgproto3.ErrorResponse{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: code, Message: message}
	answer, err := refusal.Encode(nil)
	if err == nil {
		_, err = s.conn.Write(answer)
	}
	return errors.Join(errors.New(message), err)
}

// greet accepts whoever connects, unless the database is missing or others keep the server
// busy: nobody else can reach this address.
func (s *session) greet() error {
	if _, err := jshost.Await(s.host.Call("connect", s.index)); err != nil {
		return s.refuse("3D000", "database does not exist")
	}
	if !s.isFree() {
		return s.refuse("53300", "sorry, too many clients already")
	}
	id := binary.BigEndian.AppendUint32(nil, s.id)
	var answer []byte
	for _, message := range []pgproto3.BackendMessage{
		&pgproto3.AuthenticationOk{},
		&pgproto3.ParameterStatus{Name: "server_version", Value: s.version},
		&pgproto3.ParameterStatus{Name: "client_encoding", Value: "UTF8"},
		&pgproto3.ParameterStatus{Name: "standard_conforming_strings", Value: "on"},
		&pgproto3.BackendKeyData{ProcessID: s.id, SecretKey: id},
		&pgproto3.ReadyForQuery{TxStatus: idle},
	} {
		var err error
		if answer, err = message.Encode(answer); err != nil {
			return err
		}
	}
	_, err := s.conn.Write(answer)
	return err
}

func (s *session) run() error {
	for {
		batch, ends, err := s.read()
		if err != nil {
			return err
		}
		if !s.hasTurn {
			select {
			case s.turn <- struct{}{}:
				s.hasTurn = true
			case <-s.canceled:
				return errCanceled
			}
			if s.login != "" {
				if err := s.own(s.login); err != nil {
					return err
				}
			}
		}
		if err := s.execute(batch, ends, s.conn); err != nil {
			return err
		}
		if ends && s.status == idle && !s.exclusive {
			s.pass()
		}
	}
}

// read returns messages up to one that PostgreSQL answers at once, and whether that
// ends with ReadyForQuery.
func (s *session) read() (batch []byte, ends bool, err error) {
	for {
		head, err := s.in.Peek(5)
		if err != nil {
			return nil, false, err
		}
		kind, size := head[0], 1+int(binary.BigEndian.Uint32(head[1:]))
		start := len(batch)
		batch = append(batch, make([]byte, size)...)
		if _, err := io.ReadFull(s.in, batch[start:]); err != nil {
			return nil, false, err
		}
		switch kind {
		case 'X': // Terminate
			return nil, false, io.EOF
		case 'Q', 'S', 'H': // Query, Sync, Flush
			return batch, kind != 'H', nil
		}
	}
}

var errCanceled = errors.New("the query was cancelled")

// execute gives messages to PGlite and passes the answer on while it arrives. ends is
// whether PostgreSQL says at the end that it is ready for the next one.
func (s *session) execute(message []byte, ends bool, to io.Writer) error {
	// JavaScript waits for the callback, so it must not wait for the reader.
	chunks := newQueue()
	written := make(chan error, 1)
	go func() { written <- chunks.writeTo(to) }()
	tail := []byte{}
	onData := js.FuncOf(func(_ js.Value, data []js.Value) any {
		chunk := jshost.ToBytes(data[0])
		tail = append(tail, chunk[max(0, len(chunk)-6):]...)
		tail = tail[max(0, len(tail)-6):]
		chunks.add(chunk)
		return nil
	})
	defer onData.Release()

	finished := make(chan struct{})
	go func() {
		select {
		case <-finished:
			return
		case <-s.canceled:
		}
		select {
		case <-finished:
		case <-time.After(cancelGrace):
			if s.login != "" { // The metadata is never thrown away.
				s.host.Call("restart", s.index)
			}
		}
	}()

	_, err := jshost.Await(s.host.Call("execute", s.index, jshost.FromBytes(message), onData))
	close(finished) // Not later: a slow reader is no reason to throw PGlite away.
	chunks.close()
	if err != nil {
		s.status = idle // Whatever was open is gone.
		return fmt.Errorf("PGlite: %w", err)
	}
	if len(tail) == 6 && string(tail[:5]) == "Z\x00\x00\x00\x05" { // ReadyForQuery is always the last message.
		s.status = tail[5]
	} else if ends {
		// PGlite hides that it crashed, for example because its stack was full.
		s.status = idle
		s.host.Call("restart", s.index)
		return errors.New("PGlite crashed")
	}
	return <-written
}

// own runs a statement of this package.
func (s *session) own(sql string) error {
	message, err := (&pgproto3.Query{String: sql}).Encode(nil)
	if err != nil {
		return err
	}
	return s.execute(message, true, io.Discard)
}

// pass lets the next connection work.
func (s *session) pass() {
	s.hasTurn = false
	<-s.turn
}

func (s *session) close() {
	s.mu.Lock()
	delete(s.sessions, s.id)
	s.mu.Unlock()
	if !s.hasTurn {
		return
	}
	if s.status != idle {
		_ = s.own("ROLLBACK")
	}
	if s.exclusive {
		_ = s.own("DISCARD ALL")
	}
	s.pass()
}

// queue holds the answers that the reader has not taken yet.
type queue struct {
	mu     sync.Mutex
	filled *sync.Cond
	chunks [][]byte
	closed bool
}

func newQueue() *queue {
	q := new(queue)
	q.filled = sync.NewCond(&q.mu)
	return q
}

func (q *queue) add(chunk []byte) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.chunks = append(q.chunks, chunk)
		q.filled.Signal()
	}
}

func (q *queue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	q.filled.Signal()
}

// writeTo ends when the queue is closed and empty. After an error, what is still
// added is dropped.
func (q *queue) writeTo(w io.Writer) error {
	for {
		q.mu.Lock()
		for len(q.chunks) == 0 && !q.closed {
			q.filled.Wait()
		}
		chunks := q.chunks
		q.chunks = nil
		q.mu.Unlock()
		if len(chunks) == 0 {
			return nil
		}
		for _, chunk := range chunks {
			if _, err := w.Write(chunk); err != nil {
				q.close()
				return err
			}
		}
	}
}
