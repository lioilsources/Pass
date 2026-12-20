package asc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Reads are repeated after a server error, client errors and writes are not.
func TestOnlyReadsAreRetried(t *testing.T) {
	for name, tc := range map[string]struct {
		method     string
		fail       int // status of the failing answers
		failures   int // how many before a 200
		wantCalls  int
		wantStatus int // 0 = success
	}{
		"read recovers":   {"GET", 500, 2, 3, 0},
		"read gives up":   {"GET", 503, 9, 3, 503},
		"read not found":  {"GET", 404, 9, 1, 404},
		"write is single": {"POST", 500, 9, 1, 500},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				if calls <= tc.failures {
					w.WriteHeader(tc.fail)
				}
				w.Write([]byte(`{"data":[]}`))
			}))
			defer srv.Close()
			pemBytes, _ := testKeyPEM(t)
			c, err := New("K", "I", pemBytes)
			if err != nil {
				t.Fatal(err)
			}
			c.BaseURL, c.readRetries = srv.URL, []time.Duration{time.Millisecond, time.Millisecond}
			if tc.method == "GET" {
				_, err = c.Get(context.Background(), "/x", nil)
			} else {
				_, err = c.Post(context.Background(), "/x", nil)
			}
			status := 0
			if he, ok := err.(*HTTPError); ok {
				status = he.Status
			} else if err != nil {
				t.Fatal(err)
			}
			if calls != tc.wantCalls || status != tc.wantStatus {
				t.Fatalf("%d calls, status %d; want %d, %d", calls, status, tc.wantCalls, tc.wantStatus)
			}
		})
	}
}
