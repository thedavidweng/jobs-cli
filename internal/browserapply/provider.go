package browserapply

import (
	"context"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
)

// Provider routes applications that require an external browser.
type Provider struct{ Name domain.ApplicationProvider }

func (p Provider) Capabilities() domain.Capabilities { return domain.CapabilitiesFor(p.Name) }
func (p Provider) Inspect(_ context.Context, req *domain.InspectRequest) (*domain.ApplicationInspection, error) {
	if p.Name == domain.ProviderIndeed {
		target := req.Target
		target.Capabilities = p.Capabilities()
		return &domain.ApplicationInspection{Provider: p.Name, Application: target, Capabilities: p.Capabilities(), PendingAction: "official_handoff", Fingerprint: domain.Fingerprint(&target, nil, nil)}, nil
	}
	var targetURL string
	if req != nil {
		targetURL = req.Target.URL
	}
	return nil, domain.BrowserRequiredError(string(p.Name), "inspection", targetURL)
}

func (p Provider) Submit(_ context.Context, req *domain.SubmitRequest) (*domain.SubmissionResult, error) {
	var targetURL string
	if req != nil {
		targetURL = req.Target.URL
	}
	return nil, domain.BrowserRequiredError(string(p.Name), "submission", targetURL)
}
