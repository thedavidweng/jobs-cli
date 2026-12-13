package browserapply

import (
	"context"
	"strings"
	"testing"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
)

var providers = []domain.ApplicationProvider{
	domain.ProviderIndeed,
	domain.ProviderLever,
	domain.ProviderAshby,
	domain.ProviderSmartRecruiters,
	domain.ProviderExternal,
}

func TestCapabilities(t *testing.T) {
	for _, name := range providers {
		p := Provider{Name: name}
		if got := p.Capabilities(); got != domain.CapabilitiesFor(name) {
			t.Errorf("%s capabilities=%+v", name, got)
		}
	}
}

func TestInspectNilRequest(t *testing.T) {
	for _, name := range providers {
		if name == domain.ProviderIndeed {
			continue
		}
		p := Provider{Name: name}
		if _, err := p.Inspect(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "BROWSER_REQUIRED") {
			t.Errorf("%s inspect nil: %v", name, err)
		}
	}
}

func TestInspectNonNil(t *testing.T) {
	for _, name := range providers {
		p := Provider{Name: name}
		req := &domain.InspectRequest{Target: domain.ApplicationTarget{URL: "https://example.com/apply"}}
		got, err := p.Inspect(context.Background(), req)
		if name == domain.ProviderIndeed {
			if err != nil || got == nil || got.PendingAction != "official_handoff" {
				t.Errorf("indeed inspect: %+v err=%v", got, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "BROWSER_REQUIRED") || got != nil {
			t.Errorf("%s inspect: %+v err=%v", name, got, err)
		}
	}
}

func TestSubmitBrowserRequired(t *testing.T) {
	for _, name := range providers {
		p := Provider{Name: name}
		for _, req := range []*domain.SubmitRequest{nil, {Target: domain.ApplicationTarget{URL: "https://example.com/apply"}}} {
			if _, err := p.Submit(context.Background(), req); err == nil || !strings.Contains(err.Error(), "BROWSER_REQUIRED") {
				t.Errorf("%s submit: %v", name, err)
			}
		}
	}
}
