package netclient

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tzod/internal/protocol"
)

func TestBusyServerSaysWhenToComeBack(t *testing.T) {
	for _, x := range []struct {
		status int
		header string
		want   time.Duration
	}{
		{http.StatusTooManyRequests, "7", 7 * time.Second},
		{http.StatusServiceUnavailable, "7", 7 * time.Second},
		{http.StatusServiceUnavailable, "", 5 * time.Second},
		{http.StatusServiceUnavailable, "soon", 5 * time.Second},
		{http.StatusServiceUnavailable, "-1", time.Second},
		{http.StatusServiceUnavailable, "99999999", 30 * time.Second},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", x.header)
			w.WriteHeader(x.status)
		}))
		_, err := Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), "", protocol.Hello{})
		srv.Close()
		if busy, ok := errors.AsType[Busy](err); !ok || busy.Wait != x.want || err.Error() != protocol.Busy {
			t.Errorf("%d %q: got %#v", x.status, x.header, err)
		}
	}
}
