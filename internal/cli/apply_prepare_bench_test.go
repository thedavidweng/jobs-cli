package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/thedavidweng/jobs-cli/v2/internal/artifact"
	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
)

func benchManifestPayload() []byte {
	return []byte(`{
  "candidate": {
    "first_name": "Ada", "last_name": "Lovelace", "email": "ada@example.com",
    "phone": "+1-555-0100", "location": "Remote", "linkedin": "https://linkedin.com/in/ada",
    "website": "https://ada.example.com",
    "work": [
      {"company": "Analytical Engines Inc", "position": "Engineer", "startDate": "2020-01", "endDate": "2023-12", "summary": "built engines"},
      {"company": "Difference Corp", "position": "Senior Engineer", "startDate": "2024-01", "summary": "more engines"}
    ],
    "education": [{"institution": "University of Computation", "area": "Mathematics", "studyType": "BSc"}],
    "skills": [{"name": "Go", "keywords": ["go", "distributed systems"]}],
    "languages": [{"language": "English", "fluency": "native"}]
  },
  "answers": [
    {"question_id": "question_36622854002", "value": "Because I love engines"},
    {"question_id": "question_36622854003", "value": "job_board"},
    {"question_id": "question_36622854004", "value": "true"},
    {"question_id": "question_36622854005", "value": "2024-01-15"}
  ],
  "attachments": [{"kind": "resume", "path": "/tmp/resume.pdf"}]
}`)
}

func writeBigFile(b *testing.B, size int64) string {
	b.Helper()
	path := filepath.Join(b.TempDir(), "big.pdf")
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	chunk := make([]byte, 1<<20)
	for i := range chunk {
		chunk[i] = byte(i % 251)
	}
	for written := int64(0); written < size; written += int64(len(chunk)) {
		if _, err := f.Write(chunk); err != nil {
			b.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
	return path
}

func BenchmarkPrepareParseMerge(b *testing.B) {
	payload := benchManifestPayload()
	overlay := []byte(`{"candidate":{"phone":"+1-555-0199"},"answers":[{"question_id":"q","value":"x"}]}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		input := prepareInput{}
		parsed, perr := parsePrepareInput(payload, "--manifest")
		if perr != nil {
			b.Fatal(perr)
		}
		mergePrepareInput(&input, &parsed)
		extra, perr := parsePrepareInput(overlay, "--answers")
		if perr != nil {
			b.Fatal(perr)
		}
		mergePrepareInput(&input, &extra)
		if err := decodeCandidateValues(&input); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAttachmentPrepare8MiB(b *testing.B) {
	path := writeBigFile(b, 8<<20)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		attachment, err := attachmentFromFile("resume", path)
		if err != nil {
			b.Fatal(err)
		}
		if attachment.SHA256 == "" {
			b.Fatal("missing hash")
		}
	}
}

func BenchmarkArtifactValidate8MiB(b *testing.B) {
	path := writeBigFile(b, 8<<20)
	attachment, err := attachmentFromFile("resume", path)
	if err != nil {
		b.Fatal(err)
	}
	prepared := domain.ApplicationArtifact{
		Candidate: domain.Candidate{
			FirstName: "Ada", LastName: "Lovelace", Email: "ada@example.com",
		},
		Attachments: []domain.Attachment{attachment},
	}
	inspection := domain.ApplicationInspection{
		AcceptsResume: true,
		Fields: []domain.ApplicationField{
			{Name: "first_name", Required: true, Type: "input_text"},
			{Name: "resume", Required: true, Type: "file"},
		},
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if verr := artifact.Validate(&prepared, &inspection); verr != nil {
			b.Fatalf("%v", verr)
		}
	}
}

func TestSerializeKeyValuesEscapesControlKeys(t *testing.T) {
	values := map[string]json.RawMessage{"pho\vne": json.RawMessage(`"x"`), "phone": json.RawMessage(`"1"`)}
	out := serializeKeyValues(values)
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("serialized output is not valid JSON: %v (%s)", err, out)
	}
	if len(decoded) != 2 {
		t.Fatalf("decoded keys = %v", decoded)
	}
}
