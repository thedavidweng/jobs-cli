package linkedinguest

import (
	"net/url"
	"strings"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
	"github.com/thedavidweng/jobs-cli/v2/internal/htmlscan"
)

const (
	cardClass        = "base-search-card"
	cardLinkClass    = "base-card__full-link"
	cardTitleClass   = "sr-only"
	cardTitleAlt     = "base-search-card__title"
	cardCompanyClass = "base-search-card__subtitle"
	cardLocationCls  = "job-search-card__location"
	cardDateClass    = "job-search-card__listdate"
	cardDateNewClass = "job-search-card__listdate--new"
	entityURNAttr    = "data-entity-urn"
	entityURNPrefix  = "urn:li:jobPosting:"
)

func parseCards(doc *htmlscan.Node) []*htmlscan.Node {
	return htmlscan.Nodes(doc, func(n *htmlscan.Node) bool {
		return n.Data == "div" && htmlscan.HasClass(n, cardClass)
	})
}

func jobFromCard(card *htmlscan.Node) (domain.Job, *joberrors.Error) {
	id := cardJobID(card)
	title := cardTitle(card)
	if id == "" || title == "" {
		return domain.Job{}, schemaChanged("LinkedIn Guest job card is missing a job id or title")
	}
	job := domain.NewJob(domain.SourceLinkedIn, id)
	job.Title = title
	job.Employer = cardCompany(card)
	job.Location = cardLocation(card)
	job.PostedDate = cardPosted(card)
	job.SourceURL = baseURL + "/jobs/view/" + id
	job.Workplace, job.Remote = workplaceFor(job.Title, job.Location)
	return job, nil
}

func cardJobID(card *htmlscan.Node) string {
	if urn := htmlscan.Attr(card, entityURNAttr); strings.HasPrefix(urn, entityURNPrefix) {
		if id := strings.TrimSpace(strings.TrimPrefix(urn, entityURNPrefix)); id != "" {
			return id
		}
	}
	href := htmlscan.Attr(htmlscan.Find(card, "a", cardLinkClass), "href")
	if href == "" {
		return ""
	}
	path := href
	if parsed, err := url.Parse(href); err == nil {
		path = parsed.Path
	}
	path = strings.TrimSuffix(path, "/")
	index := strings.LastIndex(path, "-")
	if index < 0 || index == len(path)-1 {
		return ""
	}
	id := path[index+1:]
	if !isDigits(id) {
		return ""
	}
	return id
}

func cardTitle(card *htmlscan.Node) string {
	if title := htmlscan.Text(htmlscan.Find(card, "span", cardTitleClass)); title != "" {
		return title
	}
	return htmlscan.Text(htmlscan.Find(card, "h3", cardTitleAlt))
}

func cardCompany(card *htmlscan.Node) string {
	heading := htmlscan.Find(card, "h4", cardCompanyClass)
	if heading == nil {
		return ""
	}
	if anchor := htmlscan.Find(heading, "a", ""); anchor != nil {
		if name := htmlscan.Text(anchor); name != "" {
			return name
		}
	}
	return htmlscan.Text(heading)
}

func cardLocation(card *htmlscan.Node) string {
	return htmlscan.Text(htmlscan.Find(card, "span", cardLocationCls))
}

func cardPosted(card *htmlscan.Node) string {
	node := htmlscan.Find(card, "time", cardDateClass)
	if node == nil {
		node = htmlscan.Find(card, "time", cardDateNewClass)
	}
	return htmlscan.Attr(node, "datetime")
}

func workplaceFor(title, location string) (domain.Workplace, bool) {
	text := strings.ToLower(title + " " + location)
	for _, keyword := range []string{"remote", "work from home", "wfh"} {
		if strings.Contains(text, keyword) {
			return domain.WorkplaceRemote, true
		}
	}
	if strings.Contains(text, "hybrid") {
		return domain.WorkplaceHybrid, false
	}
	return domain.WorkplaceUnknown, false
}

func isDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
