package workday

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
)

type workflowState struct {
	Target              domain.ApplicationTarget `json:"target"`
	InputHash           string                   `json:"input_hash"`
	AnswerHashes        map[string]string        `json:"answer_hashes"`
	Uploads             map[string]string        `json:"uploads"`
	Steps               map[string]string        `json:"steps"`
	ReviewHash          string                   `json:"review_hash,omitempty"`
	StartAttempted      bool                     `json:"start_attempted,omitempty"`
	SubmissionAttempted bool                     `json:"submission_attempted,omitempty"`
}

func inspection(t *domain.ApplicationTarget, page *pageSnapshot) *domain.ApplicationInspection {
	result := &domain.ApplicationInspection{Provider: domain.ProviderWorkday, Application: *t, Step: page.Step, PendingAction: page.Pending, Fields: page.Fields, Questions: page.Questions, Sections: page.Sections, Capabilities: domain.CapabilitiesFor(domain.ProviderWorkday)}
	for _, field := range page.Fields {
		if field.Name == "resume" {
			result.AcceptsResume = true
		}
		if field.Name == "cover_letter" {
			result.AcceptsCoverLetter = true
		}
	}
	// Existing values do not change requirements; section field definitions do.
	requirements := struct {
		Step        string
		Fingerprint string
		Sections    []domain.ApplicationSection
	}{page.Step, domain.Fingerprint(t, page.Fields, page.Questions), nil}
	for _, section := range page.Sections {
		requirements.Sections = append(requirements.Sections, domain.ApplicationSection{Name: section.Name, Fields: section.Fields})
	}
	result.Fingerprint = hash(requirements)
	return result
}

func hash(value any) string {
	data, _ := json.Marshal(value)
	return fmt.Sprintf("sha256:%x", sha256.Sum256(data))
}

func reviewHash(page *pageSnapshot) string {
	return hash(struct {
		Review    string
		Values    map[string]string
		Sections  []domain.ApplicationSection
		Fields    []domain.ApplicationField
		Questions []domain.ApplicationQuestion
	}{page.Review, page.Values, page.Sections, page.Fields, page.Questions})
}

func inputHash(a *domain.ApplicationArtifact) string {
	return hash(struct {
		Candidate   domain.Candidate
		Attachments []domain.Attachment
		Resume      json.RawMessage
		Overrides   map[string]json.RawMessage
	}{a.Candidate, a.Attachments, a.ResumeJSON, a.CandidateOverrides})
}

func (p *BrowserProvider) save(state *workflowState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p.StatePath, data, 0o600)
}

func (p *BrowserProvider) load(a *domain.ApplicationArtifact) (workflowState, error) {
	if a.ArtifactVersion != domain.ArtifactVersion || len(a.BrowserSteps) == 0 || a.Provider != domain.ProviderWorkday || a.Application.Provider != domain.ProviderWorkday {
		return workflowState{}, validation("browser execution requires a prepared v2 Workday artifact")
	}
	if a.Application.Tenant == "" || a.Application.Site == "" || a.Application.ProviderJobID == "" {
		return workflowState{}, validation("Workday requires tenant, site and Job identifiers")
	}
	if p.StatePath == "" {
		return workflowState{}, validation("--state is required for browser fill and submit")
	}
	data, err := os.ReadFile(p.StatePath)
	if os.IsNotExist(err) {
		return workflowState{Target: a.Application, InputHash: inputHash(a), AnswerHashes: answerHashes(a), Steps: map[string]string{}, Uploads: map[string]string{}}, nil
	}
	if err != nil {
		return workflowState{}, err
	}
	var state workflowState
	if err := json.Unmarshal(data, &state); err != nil {
		return state, err
	}
	if state.Target.URL != a.Application.URL || state.Target.Tenant != a.Application.Tenant || state.Target.Site != a.Application.Site || state.Target.ProviderJobID != a.Application.ProviderJobID {
		return state, validation("workflow state belongs to a different Application Target")
	}
	if state.InputHash != inputHash(a) {
		return state, validation("reviewed candidate/attachments changed; use a new state file and review again")
	}
	if state.Steps == nil || state.Uploads == nil || state.AnswerHashes == nil {
		return state, validation("invalid browser workflow state")
	}
	currentAnswers := answerHashes(a)
	for id, digest := range state.AnswerHashes {
		if currentAnswers[id] != digest {
			return state, validation("previously reviewed answers changed; review the affected steps again")
		}
	}
	for id := range currentAnswers {
		if _, known := state.AnswerHashes[id]; known {
			continue
		}
		pendingQuestion := false
		for index := range a.BrowserSteps {
			step := &a.BrowserSteps[index]
			for _, question := range step.Questions {
				if question.ID != id {
					continue
				}
				if _, completed := state.Steps[step.Step]; completed {
					return state, validation("answer added to an already completed step; review the affected step again")
				}
				pendingQuestion = true
			}
		}
		if !pendingQuestion {
			return state, validation("new answers must belong to an inspected, uncompleted step")
		}
		state.ReviewHash = ""
	}
	state.AnswerHashes = currentAnswers
	return state, nil
}

func answerHashes(a *domain.ApplicationArtifact) map[string]string {
	result := make(map[string]string, len(a.Answers))
	for _, answer := range a.Answers {
		result[answer.QuestionID] = hash(answer.Value)
	}
	return result
}

func approved(a *domain.ApplicationArtifact, i *domain.ApplicationInspection) bool {
	for index := range a.BrowserSteps {
		step := &a.BrowserSteps[index]
		if step.Step == i.Step && step.Fingerprint == i.Fingerprint {
			return true
		}
	}
	return false
}

func completedPreparedSteps(a *domain.ApplicationArtifact, state *workflowState, current *pageSnapshot) bool {
	if !a.RequirementsValidated || len(state.Steps) == 0 {
		return false
	}
	for index := range a.BrowserSteps {
		step := &a.BrowserSteps[index]
		if step.PendingAction != "" || step.Step == current.Step {
			continue
		}
		if state.Steps[step.Step] != step.Fingerprint {
			return false
		}
	}
	return true
}
