package greenhouse

import (
	"bytes"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"testing"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
)

func benchBigFile(b *testing.B, size int64) string {
	b.Helper()
	path := filepath.Join(b.TempDir(), "big-resume.pdf")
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

func benchArtifact(path string) *domain.ApplicationArtifact {
	return &domain.ApplicationArtifact{
		Candidate: domain.Candidate{
			FirstName: "Ada", LastName: "Lovelace", Email: "ada@example.com", Phone: "+1-555-0100",
		},
		Answers: []domain.ApplicationAnswer{
			{QuestionID: "question_36622854002", Value: "Because I love engines"},
		},
		Attachments: []domain.Attachment{
			{Kind: "resume", Path: path, Filename: "big-resume.pdf", ContentType: "application/pdf", Size: 8 << 20},
		},
	}
}

func benchInspectionParts() ([]domain.ApplicationField, []domain.ApplicationQuestion) {
	fields := []domain.ApplicationField{
		{Name: "first_name", Required: true, Type: "input_text"},
		{Name: "last_name", Required: true, Type: "input_text"},
		{Name: "email", Required: true, Type: "input_text"},
		{Name: "phone", Type: "input_text"},
		{Name: "resume", Required: true, Type: "file"},
	}
	questions := []domain.ApplicationQuestion{
		{ID: "question_36622854002", Type: "textarea", Required: true},
	}
	return fields, questions
}

func BenchmarkWriteApplication8MiB(b *testing.B) {
	path := benchBigFile(b, 8<<20)
	app := benchArtifact(path)
	fields, questions := benchInspectionParts()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		if err := writeApplication(writer, app, fields, questions, true, false); err != nil {
			b.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			b.Fatal(err)
		}
		if body.Len() < 8<<20 {
			b.Fatal("body too small")
		}
	}
}

func BenchmarkStreamApplication8MiB(b *testing.B) {
	path := benchBigFile(b, 8<<20)
	app := benchArtifact(path)
	fields, questions := benchInspectionParts()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pr, pw := io.Pipe()
		writer := multipart.NewWriter(pw)
		done := make(chan error, 1)
		go func() {
			err := writeApplication(writer, app, fields, questions, true, false)
			if err == nil {
				err = writer.Close()
			}
			_ = pw.CloseWithError(err)
			done <- err
		}()
		n, err := io.Copy(io.Discard, pr)
		if err != nil {
			b.Fatal(err)
		}
		if err := <-done; err != nil {
			b.Fatal(err)
		}
		if n < 8<<20 {
			b.Fatal("stream too small")
		}
	}
}
