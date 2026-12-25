package voyager

import (
	"strconv"
	"strings"
	"testing"
)

func BenchmarkEncodeVariables(b *testing.B) {
	variables := &searchVariables{
		keywords: "staff go developer", locationGeoURN: "urn:li:fsd_geo:103366113", includeLocation: true,
		count: 25, includeJobState: true, remoteOnly: true, sortBy: "R", spellCorrection: true,
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := EncodeVariables(variables); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseSearch(b *testing.B) {
	payload := benchmarkSearchPayload()
	b.ReportAllocs()
	for b.Loop() {
		jobs, total, err := parseSearch(payload)
		if err != nil {
			b.Fatal(err)
		}
		if len(jobs) != 25 || total != 100 {
			b.Fatalf("jobs=%d total=%d", len(jobs), total)
		}
	}
}

func BenchmarkParseDetail(b *testing.B) {
	payload := []byte(`{"data":{"detail":{"elements":[{"jobPostingDetailSection":[{"topCardV2":{"jobPostingCard":{"jobPostingTitle":"Engineer","primaryDescription":{"text":"Acme"},"tertiaryDescription":{"text":"Remote · 2 days ago"}}}},{"jobDescription":{"jobPosting":{"description":{"text":"Build things"}}}}]}]}}}`)
	b.ReportAllocs()
	for b.Loop() {
		job, err := parseDetail(payload, "42")
		if err != nil || job.Title == "" {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseEasyApply(b *testing.B) {
	payload := []byte(`{"data":{"jobsDashOnsiteApplyApplicationByJobPosting":{"elements":[{"jobSeekerApplicationDetail":{"onsiteApply":true,"resume":{"name":"resume.pdf"}}}]}}}`)
	b.ReportAllocs()
	for b.Loop() {
		apply, err := parseEasyApply(payload)
		if err != nil || !apply.Available {
			b.Fatal(err)
		}
	}
}

func benchmarkSearchPayload() []byte {
	var elements, included strings.Builder
	for i := 1; i <= 25; i++ {
		id := strconv.Itoa(100000 + i)
		urn := "urn:li:fsd_jobPosting:" + id
		if i > 1 {
			elements.WriteByte(',')
			included.WriteByte(',')
		}
		elements.WriteString(`{"*jobPosting":"` + urn + `"}`)
		included.WriteString(`{"entityUrn":"` + urn + `","title":"Senior Go Developer ` + id + `","formattedLocation":"Vancouver, Canada (Remote)"}`)
	}
	return []byte(`{"data":{"jobsDashJobCardsByJobSearch":{"paging":{"total":100},"elements":[` + elements.String() + `]}},"included":[` + included.String() + `]}`)
}
