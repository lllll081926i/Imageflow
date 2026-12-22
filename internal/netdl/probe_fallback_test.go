package netdl

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbeFallsBackToRangedGetWhenHeadRejected(t *testing.T) {
	client, err := NewClient(ProxyOptions{ProxyMode: "direct"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Method != http.MethodGet || r.Header.Get("Range") != "bytes=0-0" {
			t.Errorf("fallback request = %s Range=%q", r.Method, r.Header.Get("Range"))
		}
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("x"))
	}))
	defer server.Close()
	code, err := Probe(context.Background(), client, server.URL+"/file")
	if err != nil || code != http.StatusPartialContent {
		t.Fatalf("Probe fallback = %d / %v, want 206", code, err)
	}
}
