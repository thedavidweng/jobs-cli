package indeed

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
	"github.com/thedavidweng/jobs-cli/v2/internal/market"
)

func normalizeJob(node *jobNode, marketCountry string, includeDiagnostics bool) (domain.Job, *joberrors.Error) {
	arena := newNormalizeArena(1)
	return normalizeJobWithArena(node, marketCountry, includeDiagnostics, arena)
}

func normalizeJobWithArena(node *jobNode, marketCountry string, includeDiagnostics bool, arena *normalizeArena) (domain.Job, *joberrors.Error) {
	if node == nil {
		return domain.Job{}, schemaDrift("job node is missing")
	}
	if node.Key == "" {
		return domain.Job{}, schemaDrift("job node has no key")
	}
	if node.Title == "" {
		return domain.Job{}, schemaDrift(fmt.Sprintf("job %s has no title", node.Key))
	}
	job := domain.NewJob(domain.SourceIndeed, node.Key)
	job.Title = node.Title
	job.Employer = employerName(node.Employer)
	job.Location = locationLabel(node.Location)
	job.Workplace, job.Remote = workplace(node.Attributes)
	job.PostedDate = postedDate(node.DatePublished)
	job.Compensation = compensationFor(node.Compensation, node.Recruit, arena)
	job.SourceURL = arena.viewJobURL(node, marketCountry)
	job.ApplicationURL = recruitViewURL(node.Recruit)
	job.Description = descriptionText(node.Description)
	if includeDiagnostics {
		raw, err := json.Marshal(node)
		if err != nil {
			return domain.Job{}, internalError("encode indeed job diagnostics", err)
		}
		job.Diagnostics = &domain.Diagnostics{SourcePayload: raw}
	}
	return job, nil
}

type normalizeArena struct {
	compensations []domain.Compensation
	amounts       []domain.CompensationAmount
	hosts         map[string]string
}

func newNormalizeArena(size int) *normalizeArena {
	return &normalizeArena{
		compensations: make([]domain.Compensation, 0, size),
		amounts:       make([]domain.CompensationAmount, 0, size),
		hosts:         make(map[string]string, 2),
	}
}

// viewJobURL links a job on its own country's Indeed site, falling back to the
// market that returned it when the job carries no Indeed market country.
func (a *normalizeArena) viewJobURL(node *jobNode, marketCountry string) string {
	country := ""
	if node.Location != nil && node.Location.CountryCode != nil {
		country = *node.Location.CountryCode
	}
	host, ok := a.hosts[country]
	if !ok {
		host, ok = market.Host(country)
		if !ok {
			host, _ = market.Host(marketCountry)
		}
		a.hosts[country] = host
	}
	return "https://" + host + "/viewjob?jk=" + node.Key
}

func employerName(node *employerNode) string {
	if node == nil || node.Name == nil {
		return ""
	}
	return *node.Name
}

func locationLabel(node *locationNode) string {
	if node == nil || node.Formatted == nil {
		return ""
	}
	if node.Formatted.Short != nil && *node.Formatted.Short != "" {
		return *node.Formatted.Short
	}
	if node.Formatted.Long != nil {
		return *node.Formatted.Long
	}
	return ""
}

func workplace(attrs []attributeNode) (domain.Workplace, bool) {
	for _, attr := range attrs {
		label := strings.TrimSpace(attr.Label)
		switch {
		case containsFold(label, "remote"):
			return domain.WorkplaceRemote, true
		case containsFold(label, "hybrid"):
			return domain.WorkplaceHybrid, false
		case containsFold(label, "on-site"), containsFold(label, "onsite"):
			return domain.WorkplaceOnsite, false
		}
	}
	return domain.WorkplaceUnknown, false
}

func postedDate(published *int64) string {
	if published == nil || *published <= 0 {
		return ""
	}
	return time.UnixMilli(*published).UTC().Format(time.RFC3339)
}

func compensationFor(node *compensationNode, recruit *recruitNode, arena *normalizeArena) *domain.Compensation {
	if node == nil {
		return nil
	}
	salary, currency := node.baseSalary()
	if salary == nil {
		return nil
	}
	arena.compensations = append(arena.compensations, domain.Compensation{Interval: intervalFor(salary.UnitOfWork)})
	out := &arena.compensations[len(arena.compensations)-1]
	if currency != nil && *currency != "" {
		out.Currency = *currency
	}
	out.Amounts = amountsFor(salary.Range, arena)
	if recruit != nil && recruit.DetailedSalary != nil {
		out.Summary = *recruit.DetailedSalary
	}
	return out
}

func (n *compensationNode) baseSalary() (salary *salaryNode, currency *string) {
	if n.BaseSalary != nil {
		return n.BaseSalary, n.CurrencyCode
	}
	if n.Estimated != nil {
		return n.Estimated.BaseSalary, n.Estimated.CurrencyCode
	}
	return nil, nil
}

func amountsFor(rng *salaryRangeNode, arena *normalizeArena) []domain.CompensationAmount {
	if rng == nil {
		return nil
	}
	switch {
	case rng.Min != nil && rng.Max != nil:
		return appendCompensationAmount(arena, domain.CompensationAmount{Kind: "range", Min: rng.Min, Max: rng.Max})
	case rng.Value != nil:
		return appendCompensationAmount(arena, domain.CompensationAmount{Kind: "exact", Min: rng.Value, Max: rng.Value})
	case rng.Min != nil:
		return appendCompensationAmount(arena, domain.CompensationAmount{Kind: "min", Min: rng.Min})
	case rng.Max != nil:
		return appendCompensationAmount(arena, domain.CompensationAmount{Kind: "max", Max: rng.Max})
	default:
		return nil
	}
}

func appendCompensationAmount(arena *normalizeArena, amount domain.CompensationAmount) []domain.CompensationAmount {
	start := len(arena.amounts)
	arena.amounts = append(arena.amounts, amount)
	return arena.amounts[start : start+1 : start+1]
}

func containsFold(value, needle string) bool {
	if !isASCII(value) {
		return strings.Contains(strings.ToLower(value), needle)
	}
	return containsFoldASCII(value, needle)
}

func isASCII(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func containsFoldASCII(value, needle string) bool {
	if len(needle) > len(value) {
		return false
	}
	for start := 0; start+len(needle) <= len(value); start++ {
		matched := true
		for i := 0; i < len(needle); i++ {
			if lowerASCII(value[start+i]) != needle[i] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func lowerASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func intervalFor(unit *string) domain.CompensationInterval {
	if unit == nil {
		return domain.IntervalUnknown
	}
	switch strings.ToUpper(strings.TrimSpace(*unit)) {
	case "YEAR":
		return domain.IntervalYear
	case "MONTH":
		return domain.IntervalMonth
	case "WEEK":
		return domain.IntervalWeek
	case "DAY":
		return domain.IntervalDay
	case "HOUR":
		return domain.IntervalHour
	default:
		return domain.IntervalUnknown
	}
}

func recruitViewURL(node *recruitNode) string {
	if node == nil || node.ViewJobURL == nil {
		return ""
	}
	return *node.ViewJobURL
}

func descriptionText(node *descriptionNode) string {
	if node == nil || node.HTML == nil {
		return ""
	}
	return *node.HTML
}
