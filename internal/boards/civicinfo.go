package boards

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	"github.com/thedavidweng/jobs-cli/v2/internal/htmlscan"
)

const civicURL = "https://www.civicinfo.bc.ca"

func (s *Source) searchCivic(ctx context.Context, req *domain.SearchRequest, offset int) (*domain.SearchPartition, error) {
	switch req.Sort {
	case "", "newest", "oldest", "soonest", "last":
	default:
		return nil, invalid("CivicInfo sort orders: newest, oldest, soonest, last")
	}
	pipe := newDetailPipeline(ctx, func(ctx context.Context, j *domain.Job) (*domain.Job, error) {
		return s.civicDetail(ctx, j.SourceJobID)
	})
	scanErr := make(chan error, 1)
	totalCh := make(chan int, 1)
	go func() {
		total, err := s.scanCivic(pipe, req, offset)
		totalCh <- total
		scanErr <- err
		pipe.closeInput()
	}()
	result := []domain.Job{}
	scanned := 0
	var fail error
	full := false
	for r := range pipe.results() {
		if fail != nil || full {
			continue
		}
		if r.err == errStopped {
			continue
		}
		scanned = r.index + 1
		if r.err != nil {
			fail = r.err
			pipe.stop()
			continue
		}
		j := r.job
		if contains(j.Location, req.Location) && (req.Remote == nil || !*req.Remote || j.Remote) {
			result = append(result, j)
		}
		if len(result) >= req.Limit {
			full = true
			pipe.stop()
		}
	}
	if fail != nil {
		return nil, fail
	}
	total := <-totalCh
	if err := <-scanErr; err != nil && !full {
		return nil, err
	}
	return partition(s.name, result, offset, offset+scanned, total, req.Limit), nil
}

// scanCivic fetches result pages and submits every card at or past the offset
// for hydration in scan order, so hydration overlaps the scan of later pages.
func (s *Source) scanCivic(pipe *detailPipeline, req *domain.SearchRequest, offset int) (int, error) {
	total := 0
	index := 0
	for scan := offset; ; {
		q := url.Values{"type": {"ss"}, "stext": {req.Keywords}, "ntd": {"25"}, "pn": {strconv.Itoa(scan/25 + 1)}}
		if req.Sort != "" {
			q.Set("ob", req.Sort)
		}
		b, err := s.get(pipe.ctx, civicURL+"/careers?"+q.Encode())
		if err != nil {
			return total, err
		}
		doc, err := document(b)
		if err != nil {
			return total, err
		}
		summary := htmlscan.ByClass(doc, "showing")
		count := htmlscan.Text(htmlscan.Tag(summary, "span"))
		total, err = strconv.Atoi(count)
		if err != nil {
			return total, schema("CivicInfo result count missing")
		}
		cards := htmlscan.Nodes(doc, func(n *htmlscan.Node) bool {
			return n.Data == "li" && strings.Contains(htmlscan.Attr(n, "class"), "jobbox-")
		})
		if len(cards) == 0 && scan < total {
			return total, schema("CivicInfo job cards missing")
		}
		start := scan % 25
		enqueued := 0
		for i := min(start, len(cards)); i < len(cards); i++ {
			link := htmlscan.Tag(htmlscan.ByClass(cards[i], "title"), "a")
			u, err := url.Parse(htmlscan.Attr(link, "href"))
			if err != nil {
				return total, schema("invalid CivicInfo job link")
			}
			id := u.Query().Get("jobid")
			if !digits(id) || htmlscan.Text(link) == "" {
				return total, schema("CivicInfo card missing job ID or title")
			}
			job := domain.NewJob(s.name, id)
			if !pipe.submit(index, &job) {
				return total, nil
			}
			index++
			enqueued++
		}
		scan += enqueued
		if scan >= total {
			return total, nil
		}
		if len(cards) < 25 {
			return total, schema("CivicInfo page shorter than result count")
		}
		if enqueued == 0 {
			scan = (scan/25 + 1) * 25
		}
	}
}

func (s *Source) civicDetail(ctx context.Context, id string) (*domain.Job, error) {
	if !digits(id) {
		return nil, invalid("CivicInfo job ID must be numeric")
	}
	rawURL := civicURL + "/careers?jobid=" + id
	b, err := s.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	doc, err := document(b)
	if err != nil {
		return nil, err
	}
	overview := htmlscan.ByClass(doc, "job-overview")
	company := htmlscan.ByClass(doc, "company-profile")
	description := htmlscan.ByClass(doc, "job-description")
	title := field(overview, "Job Title")
	if title == "" || description == nil {
		return nil, schema("CivicInfo posting missing title or description")
	}
	j := domain.NewJob(domain.SourceCivicInfo, id)
	j.Title = title
	j.Employer = htmlscan.Text(htmlscan.Tag(company, "h2"))
	j.Location = field(company, "Location")
	j.Description = htmlscan.BlockText(description)
	j.SourceURL = rawURL
	j.PostedDate = date(field(overview, "Date Posted"))
	j.ClosingDate = date(field(overview, "Expires"))
	j.EmploymentType = field(overview, "Employment Type")
	j.EmploymentLength = field(overview, "Employment Length")
	setWorkplace(&j, field(overview, "Workplace Information"))
	if rate := field(overview, "Rate"); rate != "" {
		j.Compensation = &domain.Compensation{Summary: rate}
	}
	for _, a := range htmlscan.Nodes(description, func(n *htmlscan.Node) bool { return n.Data == "a" }) {
		href := htmlscan.Attr(a, "href")
		u, err := url.Parse(href)
		if err != nil {
			continue
		}
		if (u.Scheme == "http" || u.Scheme == "https") && (contains(href, "job") || contains(href, "career") || contains(href, "apply") || contains(href, "posting") || contains(href, "position") || contains(htmlscan.Text(a), "apply")) {
			j.ApplicationURL = href
			break
		}
	}
	return &j, nil
}
