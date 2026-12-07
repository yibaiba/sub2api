package repository

import (
	"compress/gzip"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

func newGzipTestService(hosts ...string) *httpUpstreamService {
	return &httpUpstreamService{cfg: &config.Config{Gateway: config.GatewayConfig{UpstreamGzipRequestHosts: hosts}}}
}

func newGzipJSONRequest(t *testing.T, host, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "https://"+host+"/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	return req
}

func gzipRepeatableJSON() string {
	return `{"model":"glm-5.3","messages":[` +
		strings.Repeat(`{"role":"user","content":"the quick brown fox jumps over the lazy dog"},`, 800) +
		`{"role":"user","content":"end"}]}`
}

func gunzipTestBody(t *testing.T, rc io.ReadCloser) string {
	t.Helper()
	defer func() { _ = rc.Close() }()
	gz, err := gzip.NewReader(rc)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	decoded, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	return string(decoded)
}

func TestGzipUpstreamRequestBodyCompresses(t *testing.T) {
	svc := newGzipTestService("opencode.ai")
	body := gzipRepeatableJSON()
	req := newGzipJSONRequest(t, "opencode.ai", body)

	out := svc.gzipUpstreamRequestBody(req)
	if out == req {
		t.Fatal("expected the request to be compressed")
	}
	if got := out.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if out.ContentLength <= 0 || out.ContentLength >= req.ContentLength {
		t.Fatalf("ContentLength = %d, want smaller than %d", out.ContentLength, req.ContentLength)
	}
	if got := gunzipTestBody(t, out.Body); got != body {
		t.Fatal("decoded body does not match the original")
	}

	replay, err := out.GetBody()
	if err != nil {
		t.Fatal(err)
	}
	if got := gunzipTestBody(t, replay); got != body {
		t.Fatal("GetBody does not replay the original JSON")
	}
}

func TestGzipUpstreamRequestBodySkips(t *testing.T) {
	bigBody := gzipRepeatableJSON()
	tests := []struct {
		name string
		req  func(t *testing.T) *http.Request
		svc  *httpUpstreamService
	}{
		{
			name: "small body",
			svc:  newGzipTestService("opencode.ai"),
			req: func(t *testing.T) *http.Request {
				return newGzipJSONRequest(t, "opencode.ai", `{"a":1}`)
			},
		},
		{
			name: "host not allowlisted",
			svc:  newGzipTestService("example.com"),
			req: func(t *testing.T) *http.Request {
				return newGzipJSONRequest(t, "opencode.ai", bigBody)
			},
		},
		{
			name: "non json content type",
			svc:  newGzipTestService("opencode.ai"),
			req: func(t *testing.T) *http.Request {
				req := newGzipJSONRequest(t, "opencode.ai", bigBody)
				req.Header.Set("Content-Type", "text/plain")
				return req
			},
		},
		{
			name: "already encoded",
			svc:  newGzipTestService("opencode.ai"),
			req: func(t *testing.T) *http.Request {
				req := newGzipJSONRequest(t, "opencode.ai", bigBody)
				req.Header.Set("Content-Encoding", "br")
				return req
			},
		},
		{
			name: "signed body",
			svc:  newGzipTestService("opencode.ai"),
			req: func(t *testing.T) *http.Request {
				req := newGzipJSONRequest(t, "opencode.ai", bigBody)
				req.Header.Set("Digest", "sha-256=:abc:")
				return req
			},
		},
		{
			name: "incompressible",
			svc:  newGzipTestService("opencode.ai"),
			req: func(t *testing.T) *http.Request {
				raw := make([]byte, 64<<10)
				if _, err := rand.Read(raw); err != nil {
					t.Fatal(err)
				}
				return newGzipJSONRequest(t, "opencode.ai", string(raw))
			},
		},
		{
			name: "stale content length",
			svc:  newGzipTestService("opencode.ai"),
			req: func(t *testing.T) *http.Request {
				req := newGzipJSONRequest(t, "opencode.ai", bigBody)
				req.ContentLength = int64(len(bigBody)) - 10
				return req
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := tt.req(t)
			if out := tt.svc.gzipUpstreamRequestBody(req); out != req {
				t.Fatalf("%s: request should not be compressed", tt.name)
			}
		})
	}
}

func TestUpstreamGzipHostAllowed(t *testing.T) {
	patterns := []string{"opencode.ai", " *.Example.com ", "*.opencode.ai"}
	tests := []struct {
		host string
		want bool
	}{
		{"opencode.ai", true},
		{"OpenCode.AI", true},
		{"api.opencode.ai", true},
		{"example.com", false}, // wildcard requires a subdomain
		{"sub.example.com", true},
		{"badexample.com", false},
		{"other.ai", false},
	}
	for _, tt := range tests {
		if got := upstreamGzipHostAllowed(tt.host, patterns); got != tt.want {
			t.Errorf("upstreamGzipHostAllowed(%q) = %v, want %v", tt.host, got, tt.want)
		}
	}
}

func TestHTTPClientWithGzipRedirectReplay(t *testing.T) {
	for _, useTLS := range []bool{false, true} {
		name := "http"
		if useTLS {
			name = "https"
		}
		t.Run(name, func(t *testing.T) {
			testGzipRedirectReplay(t, useTLS)
		})
	}
}

type gzipWireRequest struct {
	encoding string
	length   int64
	body     string
	err      error
}

func readGzipWireRequest(r *http.Request) gzipWireRequest {
	item := gzipWireRequest{encoding: r.Header.Get("Content-Encoding"), length: r.ContentLength}
	reader, err := gzip.NewReader(r.Body)
	item.err = err
	if err != nil {
		return item
	}
	decoded, err := io.ReadAll(reader)
	item.body, item.err = string(decoded), err
	if closeErr := reader.Close(); item.err == nil {
		item.err = closeErr
	}
	return item
}

func testGzipRedirectReplay(t *testing.T, useTLS bool) {
	t.Helper()
	requests := make(chan gzipWireRequest, 2)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- readGzipWireRequest(r)
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/finish", http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	if useTLS {
		server.StartTLS()
	} else {
		server.Start()
	}
	defer server.Close()
	body := gzipRepeatableJSON()
	req, err := http.NewRequest(http.MethodPost, server.URL+"/start", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := newGzipTestService(req.URL.Hostname()).httpClientWithGzip(server.Client())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || len(requests) != 2 {
		t.Fatalf("status=%d requests=%d, want successful redirect and two requests", resp.StatusCode, len(requests))
	}
	for range 2 {
		item := <-requests
		if item.err != nil || item.encoding != "gzip" || item.body != body || item.length >= int64(len(body)) {
			t.Fatalf("gzip redirect body mismatch: error=%v encoding=%q bytes=%d", item.err, item.encoding, item.length)
		}
	}
}
