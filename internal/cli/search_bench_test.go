package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
)

type benchRoundTripper func(*http.Request) (*http.Response, error)

func (fn benchRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func benchmarkIndeedSearchPayload(b *testing.B) []byte {
	b.Helper()
	data, err := os.ReadFile("../indeed/testdata/search.json")
	if err != nil {
		b.Fatalf("read search fixture: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		b.Fatalf("decode search fixture: %v", err)
	}
	dataObj, ok := doc["data"].(map[string]any)
	if !ok {
		b.Fatalf("benchmark payload data = %T", doc["data"])
	}
	search, ok := dataObj["jobSearch"].(map[string]any)
	if !ok {
		b.Fatalf("benchmark payload jobSearch = %T", dataObj["jobSearch"])
	}
	results, ok := search["results"].([]any)
	if !ok {
		b.Fatalf("benchmark payload results = %T", search["results"])
	}
	base := append([]any(nil), results...)
	for len(results) < 100 {
		results = append(results, base...)
	}
	search["results"] = results[:100]
	payload, err := json.Marshal(doc)
	if err != nil {
		b.Fatalf("encode benchmark payload: %v", err)
	}
	return payload
}

func BenchmarkSearchCLIIndeed(b *testing.B) {
	payload := benchmarkIndeedSearchPayload(b)
	transport := benchRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewReader(payload)),
		}, nil
	})
	configDir := b.TempDir()
	args := []string{"--json", "search", "--source", "indeed", "--query", "software engineer", "--country", "US", "--limit", "100"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		app := New(&Options{Stdout: io.Discard, Stderr: io.Discard, ConfigDir: configDir, BaseTransport: transport})
		if code := app.Run(args); code != 0 {
			b.Fatalf("search exit code = %d", code)
		}
	}
}
