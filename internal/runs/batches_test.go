package runs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// slowly is a writer that takes its time for a deadline.
type slowly struct {
	http.ResponseWriter
	began, goOn chan struct{}
}

func (s *slowly) SetWriteDeadline(time.Time) error {
	s.began <- struct{}{}
	<-s.goOn
	return nil
}

// Once end returns, the handler can return too, and the writer belongs to another request.
func TestTheEndWaitsForWhoeverUsesTheWriter(t *testing.T) {
	t.Parallel()
	w := &slowly{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	b := newBatches(w)
	ctx, cancel := context.WithCancel(t.Context())
	b.watch(ctx)
	cancel()
	<-w.began
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		b.end()
	}()
	select {
	case <-ended:
		t.Error("the writer is still in use")
	case <-time.After(100 * time.Millisecond):
	}
	close(w.goOn)
	<-ended
	select {
	case <-w.began:
		t.Error("the writer is used after the end")
	case <-time.After(3 * partingTime / 10):
	}
}
