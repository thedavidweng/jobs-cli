package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/jobs-cli/v2/internal/artifact"
	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
	"github.com/thedavidweng/jobs-cli/v2/internal/resumejson"
)

type applyPrepareFlags struct {
	authenticated    bool
	answersFile      string
	manifestFile     string
	resumeJSON       string
	resume           string
	coverLetter      string
	previousArtifact string
	out              string
}

type prepareInput struct {
	candidateKeys   map[string]json.RawMessage
	candidateValues map[string]json.RawMessage
	candidateRaw    json.RawMessage
	ResumeJSON      json.RawMessage            `json:"-"`
	Candidate       domain.Candidate           `json:"candidate"`
	Answers         []domain.ApplicationAnswer `json:"answers"`
	Attachments     []domain.Attachment        `json:"attachments"`
	Resume          string                     `json:"resume"`
	CoverLetter     string                     `json:"cover_letter"`
}

type prepareInputWire struct {
	Candidate   json.RawMessage            `json:"candidate"`
	Answers     []domain.ApplicationAnswer `json:"answers"`
	Attachments []domain.Attachment        `json:"attachments"`
	Resume      string                     `json:"resume"`
	CoverLetter string                     `json:"cover_letter"`
	ResumeJSON  json.RawMessage            `json:"resume_json"`
}

func applyPrepareCmd(a *App) *cobra.Command {
	f := &applyPrepareFlags{}
	cmd := &cobra.Command{
		Use:   "prepare <job-id>",
		Short: "Validate candidate input and produce a versioned Application Artifact",
		Long: `prepare never submits anything. It validates required fields, supported
types, selected options, and referenced files, then produces an Application Artifact.

In --json mode the artifact is emitted on stdout. In human-readable mode --out <path>
is required: the CLI never chooses a default artifact path.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runApplyPrepare(cmd, f, args[0])
		},
	}
	cmd.Flags().BoolVar(&f.authenticated, "authenticated", false, "use authenticated LinkedIn (Voyager) instead of Guest")
	cmd.Flags().StringVar(&f.answersFile, "answers", "", "answers JSON file (- for stdin)")
	cmd.Flags().StringVar(&f.manifestFile, "manifest", "", "manifest JSON file embedding candidate, answers, and attachment paths (- for stdin)")
	cmd.Flags().StringVar(&f.resumeJSON, "resume-json", "", "JSON Resume v1.0.0 input file")
	cmd.Flags().StringVar(&f.resume, "resume", "", "resume file path")
	cmd.Flags().StringVar(&f.coverLetter, "cover-letter", "", "cover letter file path")
	cmd.Flags().StringVar(&f.previousArtifact, "previous-artifact", "", "previous Workday artifact to retain reviewed steps when preparing the next step")
	cmd.Flags().StringVar(&f.out, "out", "", "write the Application Artifact to this path")
	return cmd
}

func (a *App) runApplyPrepare(cmd *cobra.Command, f *applyPrepareFlags, jobID string) error {
	ctx := cmd.Context()
	job, target, err := a.loadTarget(ctx, jobID, f.authenticated)
	if err != nil {
		return err
	}
	provider, perr := a.applyProvider(target.Provider)
	if perr != nil {
		return perr
	}
	inspection, ierr := provider.Inspect(ctx, &domain.InspectRequest{Job: job, Target: target})
	if ierr != nil {
		return joberrors.From(ierr)
	}

	input, inputErr := a.prepareInputs(f)
	if inputErr != nil {
		return inputErr
	}
	attachments, attachmentErr := collectAttachments(&input, f)
	if attachmentErr != nil {
		return attachmentErr
	}

	prepared := domain.ApplicationArtifact{
		PendingAction: inspection.PendingAction, RequirementsValidated: inspection.PendingAction == "",
		SchemaVersion:      domain.ArtifactSchemaVersion,
		ArtifactVersion:    domain.ArtifactVersion,
		GeneratedAt:        time.Now().UTC().Format(time.RFC3339),
		JobID:              job.ID,
		JobTitle:           job.Title,
		Employer:           job.Employer,
		Provider:           target.Provider,
		Application:        target,
		Fingerprint:        inspection.Fingerprint,
		ResumeJSON:         input.ResumeJSON,
		CandidateOverrides: input.candidateKeys,
		Candidate:          input.Candidate,
		Answers:            input.Answers,
		Attachments:        attachments,
	}

	if target.Provider == domain.ProviderWorkday {
		if f.previousArtifact != "" {
			previous, err := a.loadArtifact(f.previousArtifact)
			if err != nil {
				return err
			}
			if previous.Application.URL != target.URL {
				return invalid("previous artifact belongs to another Job")
			}
			prepared.BrowserSteps = previous.BrowserSteps
		}
		var steps []domain.ApplicationInspection
		for index := range prepared.BrowserSteps {
			step := &prepared.BrowserSteps[index]
			if step.Step != inspection.Step {
				steps = append(steps, *step)
			}
		}
		steps = append(steps, *inspection)
		prepared.BrowserSteps = steps
	}
	if inspection.PendingAction == "" {
		validationInspection := *inspection
		if target.Provider == domain.ProviderWorkday {
			validationInspection.AcceptsResume = true
			validationInspection.AcceptsCoverLetter = true
		}
		if verr := artifact.Validate(&prepared, &validationInspection); verr != nil {
			return verr
		}
	}
	warnings := artifact.Warnings(&prepared, inspection)
	if inspection.PendingAction != "" {
		warnings = append(warnings, "application requirements are unvalidated: "+inspection.PendingAction)
	}

	if f.out != "" {
		if werr := artifact.WriteFile(f.out, &prepared); werr != nil {
			return werr
		}
		if !a.jsonMode {
			fmt.Fprintf(a.out, "wrote Application Artifact for %s (%s) to %s\n", job.ID, target.Provider, f.out)
		}
		return a.emit(result{
			Data:     map[string]any{"path": f.out, "artifact": prepared},
			Warnings: warnings,
		})
	}
	if !a.jsonMode {
		return invalid("human-readable mode requires --out <path> (there is no default artifact path)")
	}
	return a.emit(result{Data: prepared, Warnings: warnings})
}

func (a *App) prepareInputs(f *applyPrepareFlags) (prepareInput, *joberrors.Error) {
	input := prepareInput{}
	if f.resumeJSON != "" {
		data, err := a.readInput(f.resumeJSON)
		if err != nil {
			return input, err
		}
		candidate, err := resumejson.Parse(data)
		if err != nil {
			return input, err
		}
		input.Candidate, input.ResumeJSON = candidate, data
	}
	if f.answersFile != "" {
		data, rerr := a.readInput(f.answersFile)
		if rerr != nil {
			return prepareInput{}, rerr
		}
		parsed, perr := parsePrepareInput(data, "--answers")
		if perr != nil {
			return prepareInput{}, perr
		}
		mergePrepareInput(&input, &parsed)
	}
	if f.manifestFile != "" {
		data, rerr := a.readInput(f.manifestFile)
		if rerr != nil {
			return prepareInput{}, rerr
		}
		parsed, perr := parsePrepareInput(data, "--manifest")
		if perr != nil {
			return prepareInput{}, perr
		}
		mergePrepareInput(&input, &parsed)
	}
	if f.resumeJSON == "" && f.answersFile == "" && f.manifestFile == "" && f.resume == "" && f.coverLetter == "" {
		return prepareInput{}, invalid("provide candidate input via --manifest, --answers, --resume, or --cover-letter")
	}
	if derr := decodeCandidateValues(&input); derr != nil {
		return prepareInput{}, derr
	}
	return input, nil
}

func decodeCandidateValues(input *prepareInput) *joberrors.Error {
	if input.candidateValues == nil {
		return nil
	}
	var candidate domain.Candidate
	if err := json.Unmarshal(serializeKeyValues(input.candidateValues), &candidate); err != nil {
		return invalid("candidate is not valid after merging overrides: " + err.Error())
	}
	input.Candidate = candidate
	input.candidateValues = nil
	return nil
}

func parsePrepareInput(data []byte, flag string) (prepareInput, *joberrors.Error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return prepareInput{}, invalid(flag + " payload is empty")
	}
	if strings.HasPrefix(trimmed, "[") {
		answers := []domain.ApplicationAnswer{}
		if err := json.Unmarshal(data, &answers); err != nil {
			return prepareInput{}, invalid(flag + " is not a valid answer array")
		}
		return prepareInput{Answers: answers}, nil
	}
	var wire prepareInputWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return prepareInput{}, invalid(flag + " is not valid JSON: " + err.Error())
	}
	if len(wire.ResumeJSON) > 0 {
		return prepareInput{}, invalid(flag + " does not support embedded resume_json; use --resume-json <path>")
	}
	input := prepareInput{
		candidateRaw: wire.Candidate,
		Answers:      wire.Answers,
		Attachments:  wire.Attachments,
		Resume:       wire.Resume,
		CoverLetter:  wire.CoverLetter,
	}
	if len(wire.Candidate) > 0 {
		keys := map[string]json.RawMessage{}
		if err := json.Unmarshal(wire.Candidate, &keys); err != nil {
			return prepareInput{}, invalid(flag + " candidate is not a valid object: " + err.Error())
		}
		input.candidateKeys = keys
	}
	if len(input.Answers) == 0 && len(wire.Candidate) == 0 {
		asMap := map[string]any{}
		if err := json.Unmarshal(data, &asMap); err == nil {
			if _, hasAnswers := asMap["answers"]; !hasAnswers {
				if !hasAttachmentKeys(asMap) {
					for key, value := range asMap {
						input.Answers = append(input.Answers, domain.ApplicationAnswer{QuestionID: key, Value: value})
					}
				}
			}
		}
	}
	return input, nil
}

func hasAttachmentKeys(raw map[string]any) bool {
	for _, key := range []string{"attachments", "resume", "cover_letter"} {
		if _, ok := raw[key]; ok {
			return true
		}
	}
	return false
}

func mergePrepareInput(base, override *prepareInput) {
	// Merge explicit candidate keys, including intentionally empty values.
	if len(override.candidateKeys) > 0 {
		fresh := base.candidateValues == nil && len(base.candidateRaw) == 0 && candidateEmpty(&base.Candidate)
		if fresh {
			base.candidateValues = override.candidateKeys
			base.candidateKeys = override.candidateKeys
		} else {
			values := baseKeyValues(base)
			if base.candidateKeys == nil {
				base.candidateKeys = map[string]json.RawMessage{}
			}
			for key, value := range override.candidateKeys {
				values[key] = value
				base.candidateKeys[key] = value
			}
			base.candidateValues = values
		}
		base.candidateRaw = nil
	}
	if len(override.Answers) > 0 {
		base.Answers = override.Answers
	}
	if len(override.Attachments) > 0 {
		base.Attachments = override.Attachments
	}
	if override.Resume != "" {
		base.Resume = override.Resume
	}
	if override.CoverLetter != "" {
		base.CoverLetter = override.CoverLetter
	}
}

func hasCaseCollision(keys []string) bool {
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		folded := strings.ToLower(key)
		if seen[folded] {
			return true
		}
		seen[folded] = true
	}
	return false
}

func candidateEmpty(c *domain.Candidate) bool {
	return c.FullName == "" && c.FirstName == "" && c.LastName == "" && c.Email == "" &&
		c.Phone == "" && c.Location == "" && c.LinkedIn == "" && c.Website == "" &&
		len(c.Address) == 0 && len(c.Work) == 0 && len(c.Education) == 0 &&
		len(c.Skills) == 0 && len(c.Languages) == 0 && len(c.Certificates) == 0
}

func baseKeyValues(base *prepareInput) map[string]json.RawMessage {
	if base.candidateValues != nil {
		return base.candidateValues
	}
	values := map[string]json.RawMessage{}
	if len(base.candidateRaw) > 0 {
		_ = json.Unmarshal(base.candidateRaw, &values)
		return values
	}
	if data, err := json.Marshal(base.Candidate); err == nil {
		_ = json.Unmarshal(data, &values)
	}
	return values
}

func writeJSONKey(buf *bytes.Buffer, key string) {
	safe := true
	for _, r := range key {
		if r < 0x20 || r == '"' || r == '\\' {
			safe = false
			break
		}
	}
	if safe {
		buf.WriteByte('"')
		buf.WriteString(key)
		buf.WriteByte('"')
		return
	}
	data, err := json.Marshal(key)
	if err != nil {
		buf.WriteString(`""`)
		return
	}
	buf.Write(data)
}

func serializeKeyValues(values map[string]json.RawMessage) []byte {
	var buf bytes.Buffer
	buf.WriteByte('{')
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	if hasCaseCollision(keys) {
		slices.Sort(keys)
	}
	for index, key := range keys {
		if index > 0 {
			buf.WriteByte(',')
		}
		writeJSONKey(&buf, key)
		buf.WriteByte(':')
		buf.Write(values[key])
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

func collectAttachments(input *prepareInput, f *applyPrepareFlags) ([]domain.Attachment, *joberrors.Error) {
	attachments := make([]domain.Attachment, 0, len(input.Attachments))
	kinds := map[string]bool{}
	for _, item := range input.Attachments {
		if kinds[item.Kind] {
			return nil, invalid("ambiguous attachments for kind " + item.Kind)
		}
		kinds[item.Kind] = true
		normalized, err := attachmentFromFile(item.Kind, item.Path)
		if err != nil {
			return nil, err
		}
		attachments = append(attachments, normalized)
	}
	sources := []struct {
		kind string
		path string
	}{
		{"resume", input.Resume},
		{"cover_letter", input.CoverLetter},
	}
	for _, source := range sources {
		if source.path == "" {
			continue
		}
		if kinds[source.kind] {
			return nil, invalid("ambiguous attachments for kind " + source.kind)
		}
		attachment, err := attachmentFromFile(source.kind, source.path)
		if err != nil {
			return nil, err
		}
		attachments = append(attachments, attachment)
	}
	for _, source := range []struct{ kind, path string }{{"resume", f.resume}, {"cover_letter", f.coverLetter}} {
		if source.path == "" {
			continue
		}
		attachment, err := attachmentFromFile(source.kind, source.path)
		if err != nil {
			return nil, err
		}
		attachments = append(attachments, attachment)
	}
	return dedupeAttachments(attachments), nil
}

func attachmentFromFile(kind, path string) (domain.Attachment, *joberrors.Error) {
	info, err := os.Stat(path)
	if err != nil {
		return domain.Attachment{}, joberrors.New(joberrors.ApplicationIncomplete, fmt.Sprintf("%s file %s is not readable", kind, path), joberrors.CatValidation, false, err)
	}
	hash, err := artifact.SHA256File(path)
	if err != nil {
		return domain.Attachment{}, invalid("read attachment: " + err.Error())
	}
	return domain.Attachment{
		SHA256:      hash,
		Kind:        kind,
		Path:        path,
		Filename:    filepath.Base(path),
		ContentType: artifact.ContentTypeFor(path),
		Size:        info.Size(),
	}, nil
}

func dedupeAttachments(attachments []domain.Attachment) []domain.Attachment {
	seen := map[string]bool{}
	out := make([]domain.Attachment, 0, len(attachments))
	for _, attachment := range slices.Backward(attachments) {
		key := attachment.Kind
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, attachment)
	}
	slices.Reverse(out)
	return out
}
