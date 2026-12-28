package peer

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestInfo_StopsReadingAnEndlessAnswer(t *testing.T) {
	var sent atomic.Int64
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		// A JSON string that never closes, far larger than any peer answer.
		w.Write([]byte(`{"api":1,"name":"`))
		chunk := bytes.Repeat([]byte("a"), 1<<20)
		for i := 0; i < 64; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			sent.Add(1)
		}
	}))
	defer srv.Close()
	if _, err := NewHTTPClient().Info(context.Background(), srv.URL); !errors.Is(err, ErrNoPeer) {
		t.Fatalf("want ErrNoPeer, got %v", err)
	}
	<-done
	if n := sent.Load(); n >= 32 {
		t.Fatalf("the client read %d MiB of a peer answer", n)
	}
}
