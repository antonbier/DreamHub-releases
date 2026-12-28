package localca

import (
	"bufio"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// SniffTimeout is how long a new connection on the plain port may stay
// silent before it is dropped (the same bound the HTTP server puts on a
// request's headers).
var SniffTimeout = 10 * time.Second

// SniffListener lets the plain port answer HTTPS too: someone who types
// https://<box>:8765 gets the HTTPS of the box (the certificate of its own
// authority) instead of a browser error (Chrome ERR_SSL_PROTOCOL_ERROR,
// Firefox SSL_ERROR_RX_RECORD_TOO_LONG). A
// connection whose first byte starts a TLS handshake (0x16) is handed on as
// a *tls.Conn, so net/http does the handshake and sets Request.TLS; any
// other connection is handed on unchanged, the byte read put back. While
// the holder has no authority yet (the clock is not set) a TLS connection
// is closed, as before.
//
// Accept never waits for a slow client: each connection is looked at in its
// own goroutine.
func SniffListener(ln net.Listener, holder *Holder) net.Listener {
	if holder == nil {
		return ln
	}
	s := &sniffListener{Listener: ln, holder: holder, conns: make(chan net.Conn), done: make(chan struct{})}
	go s.loop()
	return s
}

type sniffListener struct {
	net.Listener
	holder *Holder
	conns  chan net.Conn
	done   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	err    error
}

func (s *sniffListener) loop() {
	for {
		c, err := s.Listener.Accept()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			s.mu.Lock()
			s.err = err
			s.mu.Unlock()
			s.Close()
			return
		}
		go s.sniff(c)
	}
}

func (s *sniffListener) sniff(c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(SniffTimeout))
	br := bufio.NewReaderSize(c, 1)
	first, err := br.Peek(1)
	_ = c.SetReadDeadline(time.Time{})
	if err != nil {
		c.Close()
		return
	}
	var out net.Conn = &peekedConn{Conn: c, r: br}
	if first[0] == 0x16 { // TLS record type "handshake"
		a := s.holder.Get()
		if a == nil {
			c.Close()
			return
		}
		cfg := a.TLSConfig()
		cfg.NextProtos = []string{"http/1.1"}
		out = tls.Server(out, cfg)
	}
	select {
	case s.conns <- out:
	case <-s.done:
		c.Close()
	}
}

func (s *sniffListener) Accept() (net.Conn, error) {
	select {
	case c := <-s.conns:
		return c, nil
	case <-s.done:
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.err != nil {
			return nil, s.err
		}
		return nil, net.ErrClosed
	}
}

func (s *sniffListener) Close() error {
	var err error
	s.once.Do(func() {
		close(s.done)
		err = s.Listener.Close()
	})
	return err
}

// peekedConn reads through the buffer that holds the peeked byte.
type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (p *peekedConn) Read(b []byte) (int, error) { return p.r.Read(b) }

// ReadFrom keeps the kernel's sendfile for files served on the plain port
// (recordings): the writes go straight to the TCP connection.
func (p *peekedConn) ReadFrom(r io.Reader) (int64, error) {
	if rf, ok := p.Conn.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(struct{ io.Writer }{p.Conn}, r)
}

// CloseWrite lets net/http close its side gracefully, as on a bare TCP
// connection.
func (p *peekedConn) CloseWrite() error {
	if cw, ok := p.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}
