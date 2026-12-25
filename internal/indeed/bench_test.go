package indeed

import (
	"encoding/json"
	"os"
	"testing"
)

func benchmarkSearchPayload(b testing.TB) []byte {
	b.Helper()
	data, err := os.ReadFile("testdata/search.json")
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

func BenchmarkParseSearchResponse(b *testing.B) {
	payload := benchmarkSearchPayload(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		jobs, _, err := parseSearchResponse(payload, "US", false)
		if err != nil {
			b.Fatalf("parse search response: %v", err)
		}
		if len(jobs) != 100 {
			b.Fatalf("jobs = %d, want 100", len(jobs))
		}
	}
}

func BenchmarkNormalizeSearchJobs(b *testing.B) {
	payload := benchmarkSearchPayload(b)
	var envelope searchGraphQLResponse
	if err := json.Unmarshal(payload, &envelope); err != nil {
		b.Fatalf("decode envelope: %v", err)
	}
	search := envelope.Data
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		jobs, err := jobsFromResults(search.JobSearch.Results, "US", false)
		if err != nil {
			b.Fatalf("normalize jobs: %v", err)
		}
		if len(jobs) != 100 {
			b.Fatalf("jobs = %d, want 100", len(jobs))
		}
	}
}

func BenchmarkParseSearchResponseFull(b *testing.B) {
	payload := benchmarkSearchPayload(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		jobs, _, err := parseSearchResponse(payload, "US", true)
		if err != nil {
			b.Fatalf("parse search response: %v", err)
		}
		if len(jobs) != 100 {
			b.Fatalf("jobs = %d, want 100", len(jobs))
		}
	}
}

func TestSearchDiagnosticsByteCompatible(t *testing.T) {
	payload := benchmarkSearchPayload(t)
	var reference struct {
		Data struct {
			JobSearch struct {
				Results []searchEdge `json:"results"`
			} `json:"jobSearch"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &reference); err != nil {
		t.Fatalf("decode reference payload: %v", err)
	}
	want, err := json.Marshal(reference.Data.JobSearch.Results[0].Job)
	if err != nil {
		t.Fatalf("marshal reference job: %v", err)
	}
	jobs, _, perr := parseSearchResponse(payload, "US", true)
	if perr != nil {
		t.Fatalf("parse search response: %v", perr)
	}
	got := jobs[0].Diagnostics.SourcePayload
	if string(got) != string(want) {
		t.Fatalf("diagnostics differ:\n got: %s\nwant: %s", got, want)
	}
}

func TestDetailDiagnosticsByteCompatible(t *testing.T) {
	payload, err := os.ReadFile("testdata/detail.json")
	if err != nil {
		t.Fatalf("read detail fixture: %v", err)
	}
	var reference detailGraphQLResponse
	if err := json.Unmarshal(payload, &reference); err != nil {
		t.Fatalf("decode reference payload: %v", err)
	}
	want, err := json.Marshal(reference.Data.JobData.Results[0].Job)
	if err != nil {
		t.Fatalf("marshal reference job: %v", err)
	}
	job, perr := parseDetailResponse(payload, detailJobKeyForTest(reference), "US", true)
	if perr != nil {
		t.Fatalf("parse detail response: %v", perr)
	}
	got := job.Diagnostics.SourcePayload
	if string(got) != string(want) {
		t.Fatalf("diagnostics differ:\n got: %s\nwant: %s", got, want)
	}
}

func detailJobKeyForTest(reference detailGraphQLResponse) string {
	return reference.Data.JobData.Results[0].Job.Key
}
