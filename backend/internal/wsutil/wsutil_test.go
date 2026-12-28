package wsutil

import (
	"bufio"
	"encoding/binary"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// testClient is a bare-bones WebSocket client (masked client frames, no
// fragmentation) — just enough to exercise the server side for real
// over an actual TCP connection, the same "don't just assume the wire
// format" standard this repo's other hand-rolled protocol tests hold to
// (e.g. internal/dockerd's fakeDaemon).
type testClient struct {
	conn net.Conn
	br   *bufio.Reader
}

func dialTestClient(t *testing.T, addr string) *testClient {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	req := "GET /ws HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("got status %d, want 101", resp.StatusCode)
	}
	return &testClient{conn: conn, br: br}
}

func (c *testClient) send(opcode int, payload []byte) {
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	masked := make([]byte, len(payload))
	for i, b := range payload {
		masked[i] = b ^ mask[i%4]
	}
	head := []byte{0x80 | byte(opcode), 0x80 | byte(len(payload))}
	_, _ = c.conn.Write(head)
	_, _ = c.conn.Write(mask[:])
	_, _ = c.conn.Write(masked)
}

func (c *testClient) recv() (opcode int, payload []byte) {
	var head [2]byte
	_, _ = c.br.Read(head[:])
	op := int(head[0] & 0x0F)
	n := uint64(head[1] & 0x7F)
	if n == 126 {
		var ext [2]byte
		_, _ = c.br.Read(ext[:])
		n = uint64(binary.BigEndian.Uint16(ext[:]))
	}
	data := make([]byte, n)
	_, _ = c.br.Read(data)
	return op, data
}

func TestUpgrade_EchoRoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := Upgrade(w, r)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		op, data, err := conn.ReadMessage()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.WriteMessage(op, data)
	}))
	defer srv.Close()

	c := dialTestClient(t, srv.Listener.Addr().String())
	defer c.conn.Close()

	c.send(OpBinary, []byte("hello"))
	op, data := c.recv()
	if op != OpBinary || string(data) != "hello" {
		t.Fatalf("got opcode %d, payload %q", op, data)
	}
}

func TestUpgrade_RejectsPlainRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := Upgrade(w, r); err == nil {
			t.Error("want an error for a non-websocket request")
		}
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("got status %d, want 400", resp.StatusCode)
	}
}

func TestReadMessage_RefusesAHugeFrameBeforeAllocating(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := Upgrade(w, r)
		if err != nil {
			return
		}
		defer conn.Close()
		if _, _, err := conn.ReadMessage(); err != ErrFrameTooLarge {
			t.Errorf("got %v, want ErrFrameTooLarge", err)
		}
	}))
	defer srv.Close()
	c := dialTestClient(t, srv.Listener.Addr().String())
	defer c.conn.Close()
	// FIN+binary, masked, 64-bit length of 2^62, then the mask key.
	c.conn.Write([]byte{0x82, 0xFF, 0x40, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 4})
	c.conn.Read(make([]byte, 1)) // returns when the server has closed
}

func TestUpgrade_RefusesAForeignOrigin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conn, err := Upgrade(w, r); err == nil {
			conn.Close()
		}
	}))
	defer srv.Close()
	for origin, want := range map[string]int{"http://evil.example": 403, "http://" + srv.Listener.Addr().String(): 101, "": 101} {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		req.Header.Set("Sec-WebSocket-Version", "13")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("Origin %q: got %d, want %d", origin, resp.StatusCode, want)
		}
	}
}
