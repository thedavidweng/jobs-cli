package workday

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
)

func testTarget() domain.ApplicationTarget {
	return domain.ApplicationTarget{
		URL:           "https://example.wd3.myworkdayjobs.com/en-US/site/job/JR1",
		Provider:      domain.ProviderWorkday,
		Tenant:        "example",
		Site:          "site",
		ProviderJobID: "JR1",
	}
}

func testArtifact() *domain.ApplicationArtifact {
	return &domain.ApplicationArtifact{
		ArtifactVersion:       domain.ArtifactVersion,
		Provider:              domain.ProviderWorkday,
		Application:           testTarget(),
		RequirementsValidated: true,
		Candidate:             domain.Candidate{FullName: "Ada Lovelace"},
		Answers:               []domain.ApplicationAnswer{{QuestionID: "q1", Value: "answer"}},
		BrowserSteps: []domain.ApplicationInspection{
			{Step: "completed", Fingerprint: "fp-completed", Questions: []domain.ApplicationQuestion{{ID: "q1"}, {ID: "q-completed"}}},
			{Step: "pending", Fingerprint: "fp-pending", Questions: []domain.ApplicationQuestion{{ID: "q-pending"}}},
		},
	}
}

func prepareState(t *testing.T, artifact *domain.ApplicationArtifact) (*BrowserProvider, workflowState) {
	t.Helper()
	provider := &BrowserProvider{StatePath: filepath.Join(t.TempDir(), "state.json")}
	state, err := provider.load(artifact)
	if err != nil {
		t.Fatalf("load initial state: %v", err)
	}
	state.Steps["completed"] = "fp-completed"
	state.ReviewHash = "review"
	if err := provider.save(&state); err != nil {
		t.Fatalf("save state: %v", err)
	}
	return provider, state
}

func TestWorkdaySaveLoadRoundTrip(t *testing.T) {
	artifact := testArtifact()
	provider, state := prepareState(t, artifact)
	loaded, err := provider.load(artifact)
	if err != nil {
		t.Fatalf("load saved state: %v", err)
	}
	if !reflect.DeepEqual(loaded, state) {
		t.Fatalf("round trip mismatch\nsaved:  %#v\nloaded: %#v", state, loaded)
	}
}

func TestWorkdayLoadRejectsTargetMismatch(t *testing.T) {
	artifact := testArtifact()
	provider, _ := prepareState(t, artifact)
	artifact.Application.ProviderJobID = "JR2"
	if _, err := provider.load(artifact); err == nil {
		t.Fatal("expected target mismatch rejection")
	}
}

func TestWorkdayLoadRejectsInputHashChange(t *testing.T) {
	artifact := testArtifact()
	provider, _ := prepareState(t, artifact)
	artifact.Candidate.FullName = "Grace Hopper"
	if _, err := provider.load(artifact); err == nil {
		t.Fatal("expected input hash rejection")
	}
}

func TestWorkdayLoadRejectsModifiedAnswer(t *testing.T) {
	artifact := testArtifact()
	provider, _ := prepareState(t, artifact)
	artifact.Answers[0].Value = "changed"
	if _, err := provider.load(artifact); err == nil {
		t.Fatal("expected modified answer rejection")
	}
}

func TestWorkdayLoadRejectsAnswerAddedToCompletedStep(t *testing.T) {
	artifact := testArtifact()
	provider, _ := prepareState(t, artifact)
	artifact.Answers = append(artifact.Answers, domain.ApplicationAnswer{QuestionID: "q-completed", Value: "new"})
	if _, err := provider.load(artifact); err == nil {
		t.Fatal("expected added answer on completed step to be rejected")
	}
}

func TestWorkdayLoadAcceptsAnswerAddedToPendingStep(t *testing.T) {
	artifact := testArtifact()
	provider, _ := prepareState(t, artifact)
	artifact.Answers = append(artifact.Answers, domain.ApplicationAnswer{QuestionID: "q-pending", Value: "new"})
	state, err := provider.load(artifact)
	if err != nil {
		t.Fatalf("expected pending-step answer to be accepted: %v", err)
	}
	if state.ReviewHash != "" {
		t.Fatal("expected pending-step answer to clear review hash")
	}
	if _, ok := state.AnswerHashes["q-pending"]; !ok {
		t.Fatal("expected new answer hash to be recorded")
	}
}

func TestWorkdayApproved(t *testing.T) {
	artifact := testArtifact()
	inspection := &domain.ApplicationInspection{Step: "pending", Fingerprint: "fp-pending"}
	if !approved(artifact, inspection) {
		t.Fatal("expected prepared step to be approved")
	}
	inspection.Fingerprint = "other"
	if approved(artifact, inspection) {
		t.Fatal("expected changed fingerprint to be rejected")
	}
}

func TestWorkdayCompletedPreparedSteps(t *testing.T) {
	artifact := testArtifact()
	state := &workflowState{Steps: map[string]string{"completed": "fp-completed"}}
	current := &pageSnapshot{Step: "pending"}
	if !completedPreparedSteps(artifact, state, current) {
		t.Fatal("expected completed prepared steps")
	}
	state.Steps["completed"] = "stale"
	if completedPreparedSteps(artifact, state, current) {
		t.Fatal("expected stale step fingerprint to be incomplete")
	}
	state.Steps["completed"] = "fp-completed"
	artifact.RequirementsValidated = false
	if completedPreparedSteps(artifact, state, current) {
		t.Fatal("expected unvalidated requirements to be incomplete")
	}
}
