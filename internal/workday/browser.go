package workday

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/thedavidweng/jobs-cli/v2/internal/artifact"
	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	"github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

type BrowserProvider struct{ Endpoint, Tab, StatePath string }

func NewBrowserProvider(endpoint, tab, state string) domain.ApplyProvider {
	return &BrowserProvider{endpoint, tab, state}
}

func (*BrowserProvider) Capabilities() domain.Capabilities {
	return domain.CapabilitiesFor(domain.ProviderWorkday)
}

func (p *BrowserProvider) Inspect(ctx context.Context, req *domain.InspectRequest) (*domain.ApplicationInspection, error) {
	browser, closeConnection, err := p.connect(ctx, &req.Target)
	if err != nil {
		return nil, err
	}
	defer closeConnection()
	page, err := readPage(browser)
	if err != nil {
		return nil, err
	}
	return inspection(&req.Target, &page), nil
}

func validation(message string) error {
	return errors.New(errors.ValidationFailed, message, errors.CatValidation, false, nil)
}

func outcome(status string, page *pageSnapshot) *domain.SubmissionResult {
	return &domain.SubmissionResult{Provider: domain.ProviderWorkday, Status: status, Receipt: map[string]any{"step": page.Step, "pending_action": page.Pending, "tasks": page.Tasks}}
}

func (p *BrowserProvider) Fill(ctx context.Context, req *domain.SubmitRequest) (*domain.SubmissionResult, error) {
	state, err := p.load(&req.Artifact)
	if err != nil {
		return nil, err
	}
	if err := artifact.Validate(&req.Artifact, &domain.ApplicationInspection{AcceptsResume: true, AcceptsCoverLetter: true}); err != nil {
		return nil, err
	}
	if state.SubmissionAttempted {
		return nil, validation("submission was already attempted; inspect the browser receipt, do not retry automatically")
	}
	browser, closeConnection, err := p.connect(ctx, &req.Target)
	if err != nil {
		return nil, err
	}
	defer closeConnection()
	for {
		page, err := readPage(browser)
		if err != nil {
			return nil, err
		}
		if page.Pending == "start_application_required" && req.Artifact.PendingAction == "start_application_required" {
			if state.StartAttempted {
				return outcome("start_uncertain", &page), nil
			}
			state.StartAttempted = true
			if err := p.save(&state); err != nil {
				return nil, err
			}
			if err := clickAndWait(browser, page.Controls["start"], `!document.querySelector('[data-automation-id="adventureButton"]')`); err != nil {
				return outcome("start_uncertain", &page), nil
			}
			continue
		}
		if page.Pending != "" {
			return outcome(page.Pending, &page), nil
		}
		if page.Receipt != "" {
			return outcome("already_submitted", &page), nil
		}
		if page.Controls["submit"] != "" {
			for _, attachment := range req.Artifact.Attachments {
				if state.Uploads[attachment.Kind] != attachment.SHA256 {
					result := outcome("missing_answers", &page)
					result.Receipt["detail"] = "document not uploaded: " + attachment.Kind
					return result, nil
				}
			}
			if !completedPreparedSteps(&req.Artifact, &state, &page) {
				return outcome("review_required", &page), nil
			}
			if state.ReviewHash != "" && state.ReviewHash != reviewHash(&page) {
				return nil, validation("review values changed; return to the affected step, prepare and fill again")
			}

			// Only values actually rendered at review can be approved.
			state.ReviewHash = reviewHash(&page)
			if err := p.save(&state); err != nil {
				return nil, err
			}
			return outcome("review_ready", &page), nil
		}
		i := inspection(&req.Target, &page)
		if !approved(&req.Artifact, i) {
			result := outcome("requirements_changed", &page)
			result.Receipt["inspection"] = i
			return result, nil
		}
		validationInspection := *i
		validationInspection.AcceptsResume = true
		validationInspection.AcceptsCoverLetter = true
		if err := artifact.Validate(&req.Artifact, &validationInspection); err != nil {
			return nil, err
		}
		if err := p.save(&state); err != nil {
			return nil, err
		}
		var pending string
		if err := evaluate(browser, fillScript, &pending, req.Artifact, json.RawMessage(bindingsJSON)); err != nil {
			return nil, err
		}
		if strings.HasPrefix(pending, "row_added:") {
			var added struct {
				Selector string `json:"selector"`
				Count    int    `json:"count"`
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(pending, "row_added:")), &added); err != nil {
				return nil, err
			}
			if err := browser.Timeout(5 * time.Second).Wait(rod.Eval(`(selector, count) => document.querySelectorAll(selector).length > count`, added.Selector, added.Count)); err != nil {
				return nil, err
			}
			continue
		}
		if pending != "" {
			result := outcome("missing_answers", &page)
			result.Receipt["detail"] = pending
			return result, nil
		}
		// Conditional controls may appear after filling; inspect before saving/advancing.
		updated, err := readPage(browser)
		if err != nil {
			return nil, err
		}
		if updated.Pending != "" {
			return outcome(updated.Pending, &updated), nil
		}
		updatedInspection := inspection(&req.Target, &updated)
		if !approved(&req.Artifact, updatedInspection) {
			result := outcome("requirements_changed", &updated)
			result.Receipt["inspection"] = updatedInspection
			return result, nil
		}
		if err := evaluate(browser, fillScript, &pending, req.Artifact, json.RawMessage(bindingsJSON), true); err != nil {
			return nil, err
		}
		if pending != "" {
			result := outcome("missing_answers", &updated)
			result.Receipt["detail"] = pending
			return result, nil
		}
		for _, attachment := range req.Artifact.Attachments {
			selector := updated.Controls["file:"+attachment.Kind]
			if selector == "" {
				// The document may be requested on a later wizard step.
				continue
			}
			fileInfo, err := os.Stat(attachment.Path)
			if err != nil {
				return nil, err
			}
			if fileInfo.IsDir() {
				return nil, validation("attachment is a directory")
			}
			filePath, err := filepath.Abs(attachment.Path)
			if err != nil {
				return nil, err
			}
			digest, err := fileDigest(browser, selector)
			if err != nil {
				return nil, err
			}
			if digest != attachment.SHA256 {
				if err := upload(browser, selector, filePath); err != nil {
					return nil, err
				}
				digest, err = fileDigest(browser, selector)
				if err != nil {
					return nil, err
				}
				if digest != attachment.SHA256 {
					return nil, validation("browser did not retain the reviewed " + attachment.Kind + " document")
				}
			}
			state.Uploads[attachment.Kind] = digest
			if err := p.save(&state); err != nil {
				return nil, err
			}
		}
		if updated.Controls["next"] == "" {
			return outcome("unsupported_step", &updated), nil
		}
		state.Steps[page.Step] = i.Fingerprint
		if err := p.save(&state); err != nil {
			return nil, err
		}
		if err := clickAndWait(browser, updated.Controls["next"], `document.querySelector('[data-automation-id="applyFlowPage"]')?.textContent.trim() !== args[0] || !!document.querySelector('[data-automation-id="applicationConfirmation"]')`, page.Step); err != nil {
			return nil, err
		}
	}
}

func (p *BrowserProvider) Submit(ctx context.Context, req *domain.SubmitRequest) (*domain.SubmissionResult, error) {
	state, err := p.load(&req.Artifact)
	if err != nil {
		return nil, err
	}
	if err := artifact.Validate(&req.Artifact, &domain.ApplicationInspection{AcceptsResume: true, AcceptsCoverLetter: true}); err != nil {
		return nil, err
	}
	browser, closeConnection, err := p.connect(ctx, &req.Target)
	if err != nil {
		return nil, err
	}
	defer closeConnection()
	page, err := readPage(browser)
	if err != nil {
		return nil, err
	}
	if page.Receipt != "" {
		return receipt(&page), nil
	}
	if state.SubmissionAttempted {
		return outcome("submission_uncertain", &page), nil
	}
	if page.Pending != "" {
		return outcome(page.Pending, &page), nil
	}
	if state.ReviewHash == "" || page.Controls["submit"] == "" || !completedPreparedSteps(&req.Artifact, &state, &page) {
		return outcome("review_required", &page), nil
	}
	if state.ReviewHash != reviewHash(&page) {
		return nil, validation("browser values changed after fill review; fill and review again")
	}
	state.SubmissionAttempted = true
	if err := p.save(&state); err != nil {
		return nil, err
	}
	// A submission click is never retried, even if the browser connection is lost.
	if err := clickAndWait(browser, page.Controls["submit"], `!!document.querySelector('[data-automation-id="applicationConfirmation"],[data-automation-id="thankYouMessage"]')`); err != nil {
		return outcome("submission_uncertain", &page), nil
	}
	page, err = readPage(browser)
	if err != nil {
		return outcome("submission_uncertain", &page), nil
	}
	if page.Receipt == "" {
		return outcome("submission_uncertain", &page), nil
	}
	return receipt(&page), nil
}

func receipt(page *pageSnapshot) *domain.SubmissionResult {
	result := outcome("submitted", page)
	result.Submitted = true
	result.ApplicationID = page.ApplicationID
	result.ConfirmationURL = page.URL
	result.Receipt["confirmation"] = page.Receipt
	return result
}
