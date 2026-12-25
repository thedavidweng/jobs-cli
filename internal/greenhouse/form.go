package greenhouse

import (
	"fmt"
	"io"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"

	"github.com/thedavidweng/jobs-cli/v2/internal/artifact"
	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	"github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

type partOp struct {
	file        *os.File
	name        string
	value       string
	filename    string
	contentType string
	isFile      bool
}

func planApplication(app *domain.ApplicationArtifact, fields []domain.ApplicationField, questions []domain.ApplicationQuestion, acceptsResume, acceptsCover bool) ([]partOp, error) {
	ops := []partOp{}
	for _, field := range fields {
		if artifact.IsFileField(&field) {
			continue
		}
		value := strings.TrimSpace(app.Candidate.Value(field.Name))
		if value == "" {
			continue
		}
		ops = append(ops, partOp{name: field.Name, value: value})
	}

	resume, hasResume := attachmentFor(app, "resume")
	if hasResume {
		if !acceptsResume {
			return nil, errors.New(errors.ApplicationIncomplete, "this application does not accept a resume", errors.CatValidation, false, nil)
		}
		op, err := openFileOp("resume", &resume)
		if err != nil {
			closeOps(ops)
			return nil, err
		}
		ops = append(ops, op)
	}
	cover, hasCover := attachmentFor(app, "cover_letter")
	if hasCover {
		if !acceptsCover {
			closeOps(ops)
			return nil, errors.New(errors.ApplicationIncomplete, "this application does not accept a cover letter", errors.CatValidation, false, nil)
		}
		op, err := openFileOp("cover_letter", &cover)
		if err != nil {
			closeOps(ops)
			return nil, err
		}
		ops = append(ops, op)
	}

	answers := artifact.AnswerMap(app)
	for i := range questions {
		question := &questions[i]
		value := strings.TrimSpace(answers[question.ID])
		if value == "" {
			continue
		}
		if strings.EqualFold(question.Type, "input_file") {
			file := domain.Attachment{Kind: question.ID, Path: value, Filename: filepath.Base(value)}
			op, err := openFileOp(question.ID, &file)
			if err != nil {
				closeOps(ops)
				return nil, err
			}
			ops = append(ops, op)
			continue
		}
		ops = append(ops, partOp{name: question.ID, value: value})
	}
	return ops, nil
}

func openFileOp(name string, attachment *domain.Attachment) (partOp, error) {
	file, err := os.Open(attachment.Path)
	if err != nil {
		return partOp{}, errors.New(errors.ApplicationIncomplete, fmt.Sprintf("%s file %s is not readable", name, attachment.Path), errors.CatValidation, false, err)
	}
	if info, statErr := file.Stat(); statErr != nil || info.IsDir() {
		_ = file.Close()
		return partOp{}, errors.New(errors.ApplicationIncomplete, fmt.Sprintf("%s file %s is not readable", name, attachment.Path), errors.CatValidation, false, statErr)
	}
	filename := strings.TrimSpace(attachment.Filename)
	if filename == "" {
		filename = filepath.Base(attachment.Path)
	}
	contentType := strings.TrimSpace(attachment.ContentType)
	if contentType == "" {
		contentType = artifact.ContentTypeFor(filename)
	}
	return partOp{isFile: true, file: file, name: name, filename: filename, contentType: contentType}, nil
}

func closeOps(ops []partOp) {
	for _, op := range ops {
		if op.isFile && op.file != nil {
			_ = op.file.Close()
		}
	}
}

func writePlan(writer *multipart.Writer, ops []partOp) error {
	for _, op := range ops {
		if !op.isFile {
			if err := writer.WriteField(op.name, op.value); err != nil {
				return errors.New(errors.InternalError, "encode greenhouse field "+op.name+": "+err.Error(), errors.CatInternal, false, err)
			}
			continue
		}
		if err := writeOpFilePart(writer, &op); err != nil {
			return err
		}
	}
	return nil
}

func writeOpFilePart(writer *multipart.Writer, op *partOp) error {
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", fmt.Sprintf("form-data; name=%q; filename=%q", sanitizePart(op.name), sanitizePart(op.filename)))
	header.Set("Content-Type", op.contentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return errors.New(errors.InternalError, "encode greenhouse file "+op.name+": "+err.Error(), errors.CatInternal, false, err)
	}
	if _, err := io.Copy(part, op.file); err != nil {
		return errors.New(errors.InternalError, "encode greenhouse file "+op.name+": "+err.Error(), errors.CatInternal, false, err)
	}
	return nil
}

func writeApplication(writer *multipart.Writer, app *domain.ApplicationArtifact, fields []domain.ApplicationField, questions []domain.ApplicationQuestion, acceptsResume, acceptsCover bool) error {
	ops, err := planApplication(app, fields, questions, acceptsResume, acceptsCover)
	if err != nil {
		return err
	}
	defer closeOps(ops)
	return writePlan(writer, ops)
}

func normalizeQuestions(groups []questionGroup) ([]domain.ApplicationField, []domain.ApplicationQuestion, bool, bool) {
	fields := make([]domain.ApplicationField, 0, len(groups))
	questions := make([]domain.ApplicationQuestion, 0, len(groups))
	acceptsResume, acceptsCover := false, false
	for _, group := range groups {
		for _, field := range group.Fields {
			name := strings.TrimSpace(field.Name)
			if name == "" {
				continue
			}
			label := strings.TrimSpace(group.Label)
			if label == "" {
				label = name
			}
			switch strings.ToLower(name) {
			case "resume", "resume_text":
				acceptsResume = true
				if strings.EqualFold(name, "resume") {
					fields = append(fields, domain.ApplicationField{Name: name, Label: label, Type: fileField, Required: group.Required})
				}
				continue
			case "cover_letter", "cover_letter_text":
				acceptsCover = true
				if strings.EqualFold(name, "cover_letter") {
					fields = append(fields, domain.ApplicationField{Name: name, Label: label, Type: fileField, Required: group.Required})
				}
				continue
			}
			if standardFields[strings.ToLower(name)] {
				fields = append(fields, domain.ApplicationField{Name: name, Label: label, Type: strings.TrimSpace(field.Type), Required: group.Required})
				continue
			}
			questions = append(questions, domain.ApplicationQuestion{
				ID:       name,
				Label:    label,
				Type:     strings.TrimSpace(field.Type),
				Required: group.Required,
				Options:  normalizeOptions(field.Values),
			})
		}
	}
	return fields, questions, acceptsResume, acceptsCover
}

var standardFields = map[string]bool{
	"first_name":       true,
	"last_name":        true,
	"email":            true,
	"phone":            true,
	"location":         true,
	"website":          true,
	"linkedin":         true,
	"linkedin_profile": true,
}

func normalizeOptions(values []fieldValue) []domain.QuestionOption {
	if len(values) == 0 {
		return nil
	}
	options := make([]domain.QuestionOption, 0, len(values))
	for _, value := range values {
		option := strings.TrimSpace(value.Value)
		label := strings.TrimSpace(value.Label)
		if option == "" {
			option = label
		}
		if option == "" {
			continue
		}
		options = append(options, domain.QuestionOption{Value: option, Label: label})
	}
	return options
}

func attachmentFor(app *domain.ApplicationArtifact, kind string) (domain.Attachment, bool) {
	for _, attachment := range app.Attachments {
		if attachment.Kind == kind {
			return attachment, true
		}
	}
	return domain.Attachment{}, false
}

func sanitizePart(value string) string {
	value = strings.ReplaceAll(value, "\\", "_")
	value = strings.ReplaceAll(value, `"`, "'")
	value = strings.ReplaceAll(value, "\r", "")
	value = strings.ReplaceAll(value, "\n", "")
	return value
}
