package greenhouse_test

import (
	"bytes"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
	"github.com/thedavidweng/jobs-cli/v2/internal/greenhouse"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func newClient(f roundTripFunc) *http.Client {
	return &http.Client{Transport: f}
}

const (
	boardToken = "acme"
	jobID      = "8556658002"
)

const jobSchema = `{
  "id": 8556658002,
  "title": "Backend Engineer",
  "absolute_url": "https://boards.greenhouse.io/acme/jobs/8556658002",
  "location": {"name": "Remote"},
  "questions": [
    {"label": "First Name", "required": true, "fields": [{"name": "first_name", "type": "input_text", "values": []}]},
    {"label": "Last Name", "required": true, "fields": [{"name": "last_name", "type": "input_text", "values": []}]},
    {"label": "Email", "required": true, "fields": [{"name": "email", "type": "input_text", "values": []}]},
    {"label": "Phone", "required": false, "fields": [{"name": "phone", "type": "input_text", "values": []}]},
    {"label": "Resume", "required": true, "fields": [{"name": "resume", "type": "input_file", "values": []}]},
    {"label": "Cover Letter", "required": false, "fields": [{"name": "cover_letter", "type": "input_file", "values": []}]},
    {"label": "Why do you want this role?", "required": true, "fields": [{"name": "question_36622854002", "type": "textarea", "values": []}]},
    {"label": "How did you hear about us?", "required": false, "fields": [{"name": "question_36622854003", "type": "multi_value_single_select", "values": [{"label": "Job board", "value": "job_board"}, {"label": "Referral", "value": "referral"}]}]}
  ]
}`

func greenhouseTarget() domain.ApplicationTarget {
	return domain.ApplicationTarget{
		URL:      "https://boards.greenhouse.io/acme/jobs/8556658002",
		Provider: domain.ProviderGreenhouse,
	}
}

func requireCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error code %s, got nil", code)
	}
	got := joberrors.From(err)
	if got.Code != joberrors.Code(code) {
		t.Fatalf("error code = %s, want %s (%v)", got.Code, code, err)
	}
}

func TestInspectNormalizesQuestionSchema(t *testing.T) {
	var got *http.Request
	client := newClient(func(req *http.Request) (*http.Response, error) {
		got = req
		return jsonResponse(http.StatusOK, jobSchema), nil
	})
	provider := &greenhouse.Provider{Client: client, Board: "acme", APIKey: "fixture-key"}

	inspection, err := provider.Inspect(context.Background(), &domain.InspectRequest{Target: greenhouseTarget()})
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if got.Method != http.MethodGet {
		t.Fatalf("method = %s, want GET", got.Method)
	}
	if got.URL.Host != "boards-api.greenhouse.io" || got.URL.Path != "/v1/boards/acme/jobs/8556658002" {
		t.Fatalf("request URL = %s", got.URL.String())
	}
	if got.URL.Query().Get("questions") != "true" {
		t.Fatalf("questions query = %q, want true", got.URL.Query().Get("questions"))
	}
	if got.Header.Get("Accept") != "application/json" {
		t.Fatalf("accept header = %q", got.Header.Get("Accept"))
	}
	if inspection.Provider != domain.ProviderGreenhouse {
		t.Fatalf("provider = %s", inspection.Provider)
	}
	if !inspection.AcceptsResume || !inspection.AcceptsCoverLetter {
		t.Fatalf("accepts resume=%t cover=%t", inspection.AcceptsResume, inspection.AcceptsCoverLetter)
	}
	if !inspection.Capabilities.NativeSubmit || inspection.Capabilities.BrowserRequired {
		t.Fatalf("capabilities = %+v", inspection.Capabilities)
	}
	fields := map[string]domain.ApplicationField{}
	for _, field := range inspection.Fields {
		fields[field.Name] = field
	}
	for _, name := range []string{"first_name", "last_name", "email"} {
		field, ok := fields[name]
		if !ok || !field.Required || field.Type != "input_text" {
			t.Fatalf("field %s = %+v", name, field)
		}
	}
	if field, ok := fields["resume"]; !ok || !field.Required || field.Type != "file" {
		t.Fatalf("resume field = %+v (present=%t)", field, ok)
	}
	if len(inspection.Questions) != 2 {
		t.Fatalf("questions = %+v", inspection.Questions)
	}
	text := inspection.Questions[0]
	if text.ID != "question_36622854002" || text.Type != "textarea" || !text.Required || text.Label != "Why do you want this role?" {
		t.Fatalf("textarea question = %+v", text)
	}
	selectQuestion := inspection.Questions[1]
	if len(selectQuestion.Options) != 2 || selectQuestion.Options[0].Value != "job_board" || selectQuestion.Options[1].Label != "Referral" {
		t.Fatalf("select options = %+v", selectQuestion.Options)
	}
	if inspection.Application.BoardToken != boardToken || inspection.Application.ProviderJobID != jobID {
		t.Fatalf("application identifiers = %+v", inspection.Application)
	}
	wantFingerprint := domain.Fingerprint(&inspection.Application, inspection.Fields, inspection.Questions)
	if inspection.Fingerprint != wantFingerprint {
		t.Fatalf("fingerprint = %s, want %s", inspection.Fingerprint, wantFingerprint)
	}
}

func TestInspectDerivesIdentifiersFromEmbedURL(t *testing.T) {
	client := newClient(func(*http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, jobSchema), nil
	})
	provider := &greenhouse.Provider{Client: client, Board: "acme", APIKey: "fixture-key"}
	target := domain.ApplicationTarget{
		URL:      "https://acme.example.com/careers?gh_jid=8556658002&for=acme",
		Provider: domain.ProviderGreenhouse,
	}
	inspection, err := provider.Inspect(context.Background(), &domain.InspectRequest{Target: target})
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if inspection.Application.BoardToken != boardToken || inspection.Application.ProviderJobID != jobID {
		t.Fatalf("derived identifiers = %+v", inspection.Application)
	}
}

func TestInspectRequiresBoardIdentifiers(t *testing.T) {
	provider := &greenhouse.Provider{Client: newClient(func(*http.Request) (*http.Response, error) {
		t.Fatal("no request should be sent without board identifiers")
		return nil, nil
	})}
	target := domain.ApplicationTarget{URL: "https://example.com/jobs/1", Provider: domain.ProviderGreenhouse}
	_, err := provider.Inspect(context.Background(), &domain.InspectRequest{Target: target})
	requireCode(t, err, "ATS_RESOLUTION_FAILED")
}

func TestSubmitRequiresBoardIdentifiersBeforeCredentials(t *testing.T) {
	provider := &greenhouse.Provider{Client: newClient(func(*http.Request) (*http.Response, error) {
		t.Fatal("no request should be sent without board identifiers")
		return nil, nil
	})}
	target := domain.ApplicationTarget{URL: "https://example.com/jobs/1", Provider: domain.ProviderGreenhouse}
	_, err := provider.Submit(context.Background(), &domain.SubmitRequest{Target: target})
	requireCode(t, err, "ATS_RESOLUTION_FAILED")
}

func TestInspectSurfacesSchemaDrift(t *testing.T) {
	client := newClient(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/html"}},
			Body:       io.NopCloser(strings.NewReader("<html>blocked</html>")),
		}, nil
	})
	provider := &greenhouse.Provider{Client: client, Board: "acme", APIKey: "fixture-key"}
	_, err := provider.Inspect(context.Background(), &domain.InspectRequest{Target: greenhouseTarget()})
	requireCode(t, err, "API_SCHEMA_CHANGED")
}

func TestListBoardJobsPinsRequestAndParsesJobs(t *testing.T) {
	var got *http.Request
	client := newClient(func(req *http.Request) (*http.Response, error) {
		got = req
		return jsonResponse(http.StatusOK, `{"jobs":[{"id":8556658002,"title":"Backend Engineer","location":{"name":"Remote"},"updated_at":"2026-09-01T00:00:00-04:00","absolute_url":"https://boards.greenhouse.io/acme/jobs/8556658002"}]}`), nil
	})
	provider := &greenhouse.Provider{Client: client, Board: "acme", APIKey: "fixture-key"}
	jobs, err := provider.ListBoardJobs(context.Background(), boardToken)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if got.URL.String() != "https://boards-api.greenhouse.io/v1/boards/acme/jobs" {
		t.Fatalf("request URL = %s", got.URL.String())
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %+v", jobs)
	}
	if jobs[0].ID != jobID || jobs[0].Title != "Backend Engineer" || jobs[0].Location != "Remote" {
		t.Fatalf("job = %+v", jobs[0])
	}
}

type capturedSubmission struct {
	requests int
	url      string
	content  []byte
	header   http.Header
}

func submitFixture(t *testing.T, schema, answerPath string) *capturedSubmission {
	t.Helper()
	dir := t.TempDir()
	resume := filepath.Join(dir, "ada-resume.pdf")
	cover := filepath.Join(dir, "cover.txt")
	if err := os.WriteFile(resume, []byte("resume-bytes"), 0o600); err != nil {
		t.Fatalf("write resume: %v", err)
	}
	if err := os.WriteFile(cover, []byte("cover-bytes"), 0o600); err != nil {
		t.Fatalf("write cover: %v", err)
	}
	captured := &capturedSubmission{}
	client := newClient(func(req *http.Request) (*http.Response, error) {
		captured.requests++
		if req.Method == http.MethodPost {
			captured.url = req.URL.String()
			captured.header = req.Header.Clone()
			data, err := io.ReadAll(req.Body)
			if err != nil {
				t.Fatalf("read post body: %v", err)
			}
			captured.content = data
			return jsonResponse(http.StatusOK, `{"id":987654321,"success":true}`), nil
		}
		return jsonResponse(http.StatusOK, schema), nil
	})
	provider := &greenhouse.Provider{Client: client, Board: "acme", APIKey: "fixture-key"}
	prepared := domain.ApplicationArtifact{
		JobID:       "indeed:1",
		Provider:    domain.ProviderGreenhouse,
		Application: greenhouseTarget(),
		Candidate: domain.Candidate{
			FirstName: "Ada",
			LastName:  "Lovelace",
			Email:     "ada@example.com",
			Phone:     "+1 555 0100",
		},
		Answers: []domain.ApplicationAnswer{
			{QuestionID: "question_36622854002", Value: "Because I like building tools"},
			{QuestionID: "question_36622854003", Value: "referral"},
		},
		Attachments: []domain.Attachment{
			{Kind: "resume", Path: resume, Filename: "ada-resume.pdf", ContentType: "application/pdf"},
			{Kind: "cover_letter", Path: cover, Filename: "cover.txt", ContentType: "text/plain"},
		},
	}
	if answerPath != "" {
		prepared.Answers = append(prepared.Answers, domain.ApplicationAnswer{QuestionID: "question_36622854099", Value: answerPath})
	}
	result, err := provider.Submit(context.Background(), &domain.SubmitRequest{Target: greenhouseTarget(), Artifact: prepared})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if !result.Submitted || result.ApplicationID != "987654321" || result.Status != "submitted" {
		t.Fatalf("result = %+v", result)
	}
	return captured
}

type capturedPart struct {
	filename    string
	contentType string
	body        string
}

func parseParts(t *testing.T, header http.Header, body []byte) map[string]capturedPart {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("parse content type: %v", err)
	}
	if mediaType != "multipart/form-data" {
		t.Fatalf("content type = %s", mediaType)
	}
	if params["boundary"] == "" {
		t.Fatal("multipart boundary is missing")
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	parts := map[string]capturedPart{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read part: %v", err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatalf("read part body: %v", err)
		}
		parts[part.FormName()] = capturedPart{
			filename:    part.FileName(),
			contentType: part.Header.Get("Content-Type"),
			body:        string(data),
		}
	}
	return parts
}

func TestSubmitSendsSingleMultipartPost(t *testing.T) {
	captured := submitFixture(t, jobSchema, "")
	if captured.requests < 2 {
		t.Fatalf("requests = %d, want at least the schema GET and one POST", captured.requests)
	}
	if captured.url != "https://boards-api.greenhouse.io/v1/boards/acme/jobs/8556658002" {
		t.Fatalf("post URL = %s", captured.url)
	}
	parts := parseParts(t, captured.header, captured.content)
	expectField := map[string]string{
		"first_name":           "Ada",
		"last_name":            "Lovelace",
		"email":                "ada@example.com",
		"phone":                "+1 555 0100",
		"question_36622854002": "Because I like building tools",
		"question_36622854003": "referral",
	}
	for name, want := range expectField {
		part, ok := parts[name]
		if !ok {
			t.Fatalf("multipart part %q is missing (parts: %v)", name, partNames(parts))
		}
		if part.body != want {
			t.Fatalf("part %q = %q, want %q", name, part.body, want)
		}
	}
	resume, ok := parts["resume"]
	if !ok {
		t.Fatal("resume part is missing")
	}
	if resume.filename != "ada-resume.pdf" || resume.contentType != "application/pdf" {
		t.Fatalf("resume disposition = %q, content-type = %q", resume.filename, resume.contentType)
	}
	if resume.body != "resume-bytes" {
		t.Fatal("resume content mismatch")
	}
	cover, ok := parts["cover_letter"]
	if !ok {
		t.Fatal("cover letter part is missing")
	}
	if cover.filename != "cover.txt" || cover.contentType != "text/plain" {
		t.Fatalf("cover disposition = %q, content-type = %q", cover.filename, cover.contentType)
	}
	if cover.body != "cover-bytes" {
		t.Fatal("cover letter content mismatch")
	}
}

func partNames(parts map[string]capturedPart) []string {
	names := make([]string, 0, len(parts))
	for name := range parts {
		names = append(names, name)
	}
	return names
}

func TestSubmitAttachesCustomFileQuestion(t *testing.T) {
	dir := t.TempDir()
	portfolio := filepath.Join(dir, "portfolio.pdf")
	if err := os.WriteFile(portfolio, []byte("portfolio-bytes"), 0o600); err != nil {
		t.Fatalf("write portfolio: %v", err)
	}
	schema := strings.Replace(jobSchema,
		`{"label": "How did you hear about us?", "required": false, "fields": [{"name": "question_36622854003", "type": "multi_value_single_select", "values": [{"label": "Job board", "value": "job_board"}, {"label": "Referral", "value": "referral"}]}]}`,
		`{"label": "Portfolio", "required": true, "fields": [{"name": "question_36622854099", "type": "input_file", "values": []}]}`,
		1)
	if schema == jobSchema {
		t.Fatal("schema replacement failed")
	}
	captured := submitFixture(t, schema, portfolio)
	parts := parseParts(t, captured.header, captured.content)
	part, ok := parts["question_36622854099"]
	if !ok {
		t.Fatalf("file question part is missing (parts: %v)", partNames(parts))
	}
	if part.filename != "portfolio.pdf" || part.body != "portfolio-bytes" {
		t.Fatalf("file question = %q / %q", part.filename, part.body)
	}
}

func TestSubmitRemoteValidationFailure(t *testing.T) {
	dir := t.TempDir()
	resume := filepath.Join(dir, "resume.pdf")
	if err := os.WriteFile(resume, []byte("resume-bytes"), 0o600); err != nil {
		t.Fatalf("write resume: %v", err)
	}
	posts := 0
	client := newClient(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost {
			posts++
			return jsonResponse(http.StatusUnprocessableEntity, `{"errors":[{"message":"Email is invalid"}]}`), nil
		}
		return jsonResponse(http.StatusOK, jobSchema), nil
	})
	provider := &greenhouse.Provider{Client: client, Board: "acme", APIKey: "fixture-key"}
	prepared := domain.ApplicationArtifact{
		Provider:    domain.ProviderGreenhouse,
		Application: greenhouseTarget(),
		Candidate:   domain.Candidate{FirstName: "Ada", LastName: "Lovelace", Email: "ada@example.com"},
		Answers:     []domain.ApplicationAnswer{{QuestionID: "question_36622854002", Value: "Because"}},
		Attachments: []domain.Attachment{{Kind: "resume", Path: resume, Filename: "resume.pdf"}},
	}
	_, err := provider.Submit(context.Background(), &domain.SubmitRequest{Target: greenhouseTarget(), Artifact: prepared})
	requireCode(t, err, "APPLICATION_INCOMPLETE")
	if posts != 1 {
		t.Fatalf("posts = %d, want exactly 1", posts)
	}
	message := joberrors.From(err).Message
	if !strings.Contains(message, "Email is invalid") {
		t.Fatalf("message = %q", message)
	}
	if strings.Contains(message, "ada@example.com") {
		t.Fatalf("remote error message leaked candidate data: %q", message)
	}
}

func TestSubmitTransportFailureIsNotRetried(t *testing.T) {
	dir := t.TempDir()
	resume := filepath.Join(dir, "resume.pdf")
	if err := os.WriteFile(resume, []byte("resume-bytes"), 0o600); err != nil {
		t.Fatalf("write resume: %v", err)
	}
	posts := 0
	client := newClient(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost {
			posts++
			return nil, io.ErrUnexpectedEOF
		}
		return jsonResponse(http.StatusOK, jobSchema), nil
	})
	provider := &greenhouse.Provider{Client: client, Board: "acme", APIKey: "fixture-key"}
	prepared := domain.ApplicationArtifact{
		Provider:    domain.ProviderGreenhouse,
		Application: greenhouseTarget(),
		Candidate:   domain.Candidate{FirstName: "Ada", LastName: "Lovelace", Email: "ada@example.com"},
		Answers:     []domain.ApplicationAnswer{{QuestionID: "question_36622854002", Value: "Because"}},
		Attachments: []domain.Attachment{{Kind: "resume", Path: resume, Filename: "resume.pdf"}},
	}
	_, err := provider.Submit(context.Background(), &domain.SubmitRequest{Target: greenhouseTarget(), Artifact: prepared})
	requireCode(t, err, "NETWORK_UNREACHABLE")
	if posts != 1 {
		t.Fatalf("posts = %d, want exactly 1 (no retry)", posts)
	}
}

func TestSubmitRejectsUnacceptedCoverLetterBeforePost(t *testing.T) {
	dir := t.TempDir()
	resume := filepath.Join(dir, "resume.pdf")
	cover := filepath.Join(dir, "cover.txt")
	for _, path := range []string{resume, cover} {
		if err := os.WriteFile(path, []byte("bytes"), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	posts := 0
	client := newClient(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost {
			posts++
		}
		return jsonResponse(http.StatusOK, strings.Replace(jobSchema,
			`{"label": "Cover Letter", "required": false, "fields": [{"name": "cover_letter", "type": "input_file", "values": []}]},`,
			"", 1)), nil
	})
	provider := &greenhouse.Provider{Client: client, Board: "acme", APIKey: "fixture-key"}
	prepared := domain.ApplicationArtifact{
		Provider:    domain.ProviderGreenhouse,
		Application: greenhouseTarget(),
		Candidate:   domain.Candidate{FirstName: "Ada", LastName: "Lovelace", Email: "ada@example.com"},
		Answers:     []domain.ApplicationAnswer{{QuestionID: "question_36622854002", Value: "Because"}},
		Attachments: []domain.Attachment{
			{Kind: "resume", Path: resume, Filename: "resume.pdf"},
			{Kind: "cover_letter", Path: cover, Filename: "cover.txt"},
		},
	}
	_, err := provider.Submit(context.Background(), &domain.SubmitRequest{Target: greenhouseTarget(), Artifact: prepared})
	requireCode(t, err, "APPLICATION_INCOMPLETE")
	if posts != 0 {
		t.Fatalf("posts = %d, want 0", posts)
	}
}

func TestGreenhouseParseBoardURL(t *testing.T) {
	cases := []struct {
		name      string
		url       string
		wantToken string
		wantJobID string
	}{
		{"canonical board URL", "https://boards.greenhouse.io/acme/jobs/8556658002", "acme", "8556658002"},
		{"trailing slash", "https://boards.greenhouse.io/acme/jobs/8556658002/", "acme", "8556658002"},
		{"embed query params", "https://acme.example.com/careers?gh_jid=8556658002&for=acme", "acme", "8556658002"},
		{"empty", "", "", ""},
		{"unrelated path", "https://example.com/about", "", ""},
		{"whitespace padded", "  https://boards.greenhouse.io/acme/jobs/8556658002  ", "acme", "8556658002"},
		{"jobs segment without id", "https://boards.greenhouse.io/acme/jobs", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			token, jobID := greenhouse.ParseBoardURL(tc.url)
			if token != tc.wantToken || jobID != tc.wantJobID {
				t.Fatalf("parseBoardURL(%q) = (%q, %q), want (%q, %q)", tc.url, token, jobID, tc.wantToken, tc.wantJobID)
			}
		})
	}
}

func TestGreenhouseNormalizeQuestions(t *testing.T) {
	cases := []struct {
		name          string
		groups        []greenhouse.QuestionGroup
		wantFields    []string
		wantQuestions []string
		wantResume    bool
		wantCover     bool
	}{
		{
			name: "standard fields become fields",
			groups: []greenhouse.QuestionGroup{
				{Label: "First Name", Required: true, Fields: []greenhouse.FieldJSON{{Name: "first_name", Type: "input_text"}}},
				{Label: "Email", Required: true, Fields: []greenhouse.FieldJSON{{Name: "email", Type: "input_text"}}},
			},
			wantFields: []string{"first_name", "email"},
		},
		{
			name: "resume and cover letter set accept flags",
			groups: []greenhouse.QuestionGroup{
				{Label: "Resume", Required: true, Fields: []greenhouse.FieldJSON{{Name: "resume", Type: "input_file"}}},
				{Label: "Cover Letter", Fields: []greenhouse.FieldJSON{{Name: "cover_letter", Type: "input_file"}}},
			},
			wantFields: []string{"resume", "cover_letter"},
			wantResume: true,
			wantCover:  true,
		},
		{
			name: "resume_text alone sets accept without a file field",
			groups: []greenhouse.QuestionGroup{
				{Label: "Resume", Fields: []greenhouse.FieldJSON{{Name: "resume_text", Type: "textarea"}}},
			},
			wantResume: true,
		},
		{
			name: "custom fields become questions",
			groups: []greenhouse.QuestionGroup{
				{Label: "Why us?", Required: true, Fields: []greenhouse.FieldJSON{{Name: "question_123", Type: "textarea"}}},
			},
			wantQuestions: []string{"question_123"},
		},
		{
			name: "empty names are skipped",
			groups: []greenhouse.QuestionGroup{
				{Label: "Blank", Fields: []greenhouse.FieldJSON{{Name: "  ", Type: "input_text"}}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields, questions, resume, cover := greenhouse.NormalizeQuestions(tc.groups)
			fieldNames := make([]string, 0, len(fields))
			for _, f := range fields {
				fieldNames = append(fieldNames, f.Name)
			}
			questionIDs := make([]string, 0, len(questions))
			for _, q := range questions {
				questionIDs = append(questionIDs, q.ID)
			}
			if len(fieldNames) != len(tc.wantFields) || len(questionIDs) != len(tc.wantQuestions) {
				t.Fatalf("fields = %v, questions = %v", fieldNames, questionIDs)
			}
			for i, want := range tc.wantFields {
				if fieldNames[i] != want {
					t.Fatalf("field[%d] = %q, want %q", i, fieldNames[i], want)
				}
			}
			for i, want := range tc.wantQuestions {
				if questionIDs[i] != want {
					t.Fatalf("question[%d] = %q, want %q", i, questionIDs[i], want)
				}
			}
			if resume != tc.wantResume || cover != tc.wantCover {
				t.Fatalf("resume=%t cover=%t, want %t/%t", resume, cover, tc.wantResume, tc.wantCover)
			}
		})
	}
}

func TestGreenhouseSanitizePart(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"plain", "resume.pdf", "resume.pdf"},
		{"backslash", `re\sume.pdf`, "re_sume.pdf"},
		{"quote", `re"sume.pdf`, "re'sume.pdf"},
		{"newline", "re\nsume.pdf", "resume.pdf"},
		{"carriage return", "re\rsume.pdf", "resume.pdf"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := greenhouse.SanitizePart(tc.input); got != tc.want {
				t.Fatalf("sanitizePart(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestGreenhouseErrorDetail(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"error field", `{"error":"invalid_token"}`, "invalid_token"},
		{"message field", `{"message":"job not found"}`, "job not found"},
		{"nested errors", `{"errors":[{"field":"resume","message":"resume is required"}]}`, "resume is required"},
		{"error and message joined", `{"error":"bad","message":"worse"}`, "bad; worse"},
		{"non-JSON body collapses whitespace", "something\n  went wrong", "something went wrong"},
		{"empty body", "", ""},
		{"whitespace only", "   ", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := greenhouse.ErrorDetail(strings.NewReader(tc.body)); got != tc.want {
				t.Fatalf("errorDetail = %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("long body is truncated", func(t *testing.T) {
		long := strings.Repeat("a", 400)
		got := greenhouse.ErrorDetail(strings.NewReader(long))
		if len(got) > 303 || !strings.HasSuffix(got, "...") {
			t.Fatalf("errorDetail length = %d, want truncated to 300+ellipsis", len(got))
		}
	})
}

func reuseFixture(t *testing.T) (provider *greenhouse.Provider, gets *int, req *domain.SubmitRequest) {
	t.Helper()
	dir := t.TempDir()
	resume := filepath.Join(dir, "resume.pdf")
	if err := os.WriteFile(resume, []byte("resume-bytes"), 0o600); err != nil {
		t.Fatalf("write resume: %v", err)
	}
	getCount := 0
	client := newClient(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet {
			getCount++
		}
		if req.Method == http.MethodPost {
			_, _ = io.ReadAll(req.Body)
			return jsonResponse(http.StatusOK, `{"id":987654321,"success":true}`), nil
		}
		return jsonResponse(http.StatusOK, jobSchema), nil
	})
	provider = &greenhouse.Provider{Client: client, Board: "acme", APIKey: "fixture-key"}
	target := greenhouseTarget()
	prepared := domain.ApplicationArtifact{
		Provider:    domain.ProviderGreenhouse,
		Application: target,
		Candidate:   domain.Candidate{FirstName: "Ada", LastName: "Lovelace", Email: "ada@example.com"},
		Answers:     []domain.ApplicationAnswer{{QuestionID: "question_36622854002", Value: "Because"}},
		Attachments: []domain.Attachment{{Kind: "resume", Path: resume, Filename: "resume.pdf"}},
	}
	return provider, &getCount, &domain.SubmitRequest{Target: target, Artifact: prepared}
}

func inspectForReuse(t *testing.T, provider *greenhouse.Provider, target *domain.ApplicationTarget) *domain.ApplicationInspection {
	t.Helper()
	inspection, err := provider.Inspect(context.Background(), &domain.InspectRequest{Target: *target})
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	return inspection
}

func TestSubmitReusesMatchingInspectionWithoutSecondGet(t *testing.T) {
	provider, gets, req := reuseFixture(t)
	inspection := inspectForReuse(t, provider, &req.Target)
	baseline := *gets
	req.Artifact.Fingerprint = inspection.Fingerprint
	req.Inspection = inspection
	if _, err := provider.Submit(context.Background(), req); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if *gets != baseline {
		t.Fatalf("gets = %d, want %d (inspection reused, no metadata refetch)", *gets, baseline)
	}
}

func TestSubmitRefetchesWhenFingerprintDiffers(t *testing.T) {
	provider, gets, req := reuseFixture(t)
	inspection := inspectForReuse(t, provider, &req.Target)
	baseline := *gets
	req.Artifact.Fingerprint = "sha256:stale"
	req.Inspection = inspection
	if _, err := provider.Submit(context.Background(), req); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if *gets != baseline+1 {
		t.Fatalf("gets = %d, want %d (stale fingerprint refetches)", *gets, baseline+1)
	}
}

func TestSubmitRefetchesWhenInspectionTargetDiffers(t *testing.T) {
	provider, gets, req := reuseFixture(t)
	inspection := inspectForReuse(t, provider, &req.Target)
	baseline := *gets
	req.Artifact.Fingerprint = inspection.Fingerprint
	other := *inspection
	other.Application.ProviderJobID = "1111111111"
	other.Application.URL = "https://boards.greenhouse.io/acme/jobs/1111111111"
	req.Inspection = &other
	if _, err := provider.Submit(context.Background(), req); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if *gets != baseline+1 {
		t.Fatalf("gets = %d, want %d (mismatched target refetches)", *gets, baseline+1)
	}
}
