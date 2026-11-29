package bench

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNetworkMeasurements(t *testing.T) {
	const size = 10_000
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download":
			_, _ = io.WriteString(w, strings.Repeat("x", size))
		case "/upload":
			n, err := io.Copy(io.Discard, r.Body)
			if r.Method != http.MethodPost || err != nil || n != size {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "/incomplete":
			_, _ = io.WriteString(w, "short")
		case "/slow":
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()

	for _, tc := range []struct{ method, path, wantError string }{
		{http.MethodGet, "/download", ""},
		{http.MethodPost, "/upload", ""},
		{http.MethodGet, "/incomplete", "incomplete"},
		{http.MethodGet, "/blocked", "http_503"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			result := measureNetwork(server.Client(), tc.method, server.URL+tc.path, size)
			if result.Error != tc.wantError || (result.Mbps > 0) != (tc.wantError == "") {
				t.Fatalf("got %+v, want error %q", result, tc.wantError)
			}
		})
	}
	client := server.Client()
	client.Timeout = 40 * time.Millisecond
	if got := measureNetwork(client, http.MethodGet, server.URL+"/slow", size); got.Error != "timeout" {
		t.Fatalf("timeout: %+v", got)
	}
}
