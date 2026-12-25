package boards

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	"github.com/thedavidweng/jobs-cli/v2/internal/htmlscan"
)

func civicDetailHTML() string {
	var b strings.Builder
	b.WriteString(`<html><body><div class="company-profile"><h2>City of Vancouver</h2><h6>Location</h6><p>Vancouver, BC</p></div><div class="job-overview"><h6>Job Title</h6><p>Engineer</p><h6>Date Posted</h6><p>September 29, 2026, 3:35 pm</p><h6>Expires</h6><p>November 2, 2026, 4:30 pm</p><h6>Employment Type</h6><p>Full Time</p><h6>Rate</h6><p>$40/hr</p></div><div class="job-description">`)
	for i := 0; i < 40; i++ {
		b.WriteString(`<p>The successful candidate will build public services for the community, working with stakeholders across departments to deliver results in a timely manner.</p><ul><li>Requirement one</li><li>Requirement two</li></ul>`)
	}
	b.WriteString(`<a href="https://careers.example.com/jobs/42">Apply online</a></div></body></html>`)
	return b.String()
}

func BenchmarkParseDetailHTML(b *testing.B) {
	page := []byte(civicDetailHTML())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc, err := document(page)
		if err != nil {
			b.Fatal(err)
		}
		overview := htmlscan.ByClass(doc, "job-overview")
		description := htmlscan.ByClass(doc, "job-description")
		if htmlscan.BlockText(description) == "" || field(overview, "Job Title") == "" {
			b.Fatal("missing content")
		}
	}
}

func latencyTransport(latency time.Duration, jobs int) transport {
	return transport(func(r *http.Request) (*http.Response, error) {
		time.Sleep(latency)
		if r.URL.Query().Get("jobid") != "" {
			return reply(r, 200, `<div class="job-description">Description</div><div class="job-overview"><h6>Job Title</h6><p>Engineer</p><h6>Location</h6><p>Vancouver</p></div><div class="company-profile"><h2>City</h2><h6>Location</h6><p>Vancouver, BC</p></div>`), nil
		}
		body := fmt.Sprintf(`<p class="showing"><span>%d</span></p>`, jobs)
		for id := 1; id <= jobs; id++ {
			body += fmt.Sprintf(`<li class="jobbox-%d"><div class="title"><a href="careers?jobid=%d">Engineer</a></div></li>`, id, id)
		}
		return reply(r, 200, body), nil
	})
}

func BenchmarkCivicSearchPipeline(b *testing.B) {
	s := New(domain.SourceCivicInfo, &http.Client{Transport: latencyTransport(20*time.Millisecond, 25)})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p, err := s.Search(context.Background(), &domain.SearchRequest{Keywords: "Engineer", Limit: 25})
		if err != nil {
			b.Fatal(err)
		}
		if len(p.Jobs) != 25 {
			b.Fatalf("jobs=%d", len(p.Jobs))
		}
	}
}

func BenchmarkTransLinkSearchPipeline(b *testing.B) {
	rt := transport(func(r *http.Request) (*http.Response, error) {
		time.Sleep(20 * time.Millisecond)
		if r.URL.Hostname() == "getaway.translink.ca" || r.URL.Query().Get("JobOpeningId") == "" {
			var entries strings.Builder
			entries.WriteString("[")
			for id := 1; id <= 25; id++ {
				if id > 1 {
					entries.WriteString(",")
				}
				fmt.Fprintf(&entries, `{"title":"Engineer","url":"https://careersconnect.translink.bc.ca/psc/EXT/EMPLOYEE/HRMS/c/HRS_HRAM_FL.HRS_CG_SEARCH_FL.GBL?JobOpeningId=%d","company":"001","startDate":"2026-09-29","endDate":"N/A"}`, 20251000+id)
			}
			entries.WriteString("]")
			return reply(r, 200, entries.String()), nil
		}
		id := r.URL.Query().Get("JobOpeningId")
		return reply(r, 200, `<span id="HRS_SCH_WRK2_HRS_JOB_OPENING_ID">`+id+`</span><span id="HRS_SCH_WRK2_POSTING_TITLE">Engineer</span><span id="HRS_SCH_WRK_COMPANY_DESCR">TransLink</span><span id="HRS_SCH_WRK_HRS_DESCRLONG">Vancouver</span><div id="win0divHRS_SCH_WRK_DESCR100$0"><h2>Responsibilities</h2><span id="HRS_SCH_PSTDSC_DESCRLONG$0">Build things.</span></div>`), nil
	})
	s := New(domain.SourceTransLink, &http.Client{Transport: rt})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p, err := s.Search(context.Background(), &domain.SearchRequest{Keywords: "Engineer", Limit: 25})
		if err != nil {
			b.Fatal(err)
		}
		if len(p.Jobs) != 25 {
			b.Fatalf("jobs=%d", len(p.Jobs))
		}
	}
}
