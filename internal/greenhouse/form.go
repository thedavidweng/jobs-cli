package greenhouse

import (
	"fmt"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"

	"github.com/thedavidweng/jobs-cli/v2/internal/artifact"
	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	"github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

func writeApplication(writer *multipart.Writer, app *domain.ApplicationArtifact, fields []domain.ApplicationField, questions []domain.ApplicationQuestion, acceptsResume, acceptsCover bool) error {
	for _, field := range fields {
		if artifact.IsFileField(&field) {
			continue
		}
		value := strings.TrimSpace(app.Candidate.Value(field.Name))
		if value == "" {
			continue
		}
		if err := writer.WriteField(field.Name, value); err != nil {
			return errors.New(errors.InternalError, "encode greenhouse field "+field.Name+": "+err.Error(), errors.CatInternal, false, err)
		}
	}

	resume, hasResume := attachmentFor(app, "resume")
	if hasResume {
		if !acceptsResume {
			return errors.New(errors.ApplicationIncomplete, "this application does not accept a resume", errors.CatValidation, false, nil)
		}
		if err := writeFilePart(writer, "resume", &resume); err != nil {
			return err
		}
	}
	cover, hasCover := attachmentFor(app, "cover_letter")
	if hasCover {
		if !acceptsCover {
			return errors.New(errors.ApplicationIncomplete, "this application does not accept a cover letter", errors.CatValidation, false, nil)
		}
		if err := writeFilePart(writer, "cover_letter", &cover); err != nil {
			return err
		}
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
			if err := writeFilePart(writer, question.ID, &file); err != nil {
				return err
			}
			continue
		}
		if err := writer.WriteField(question.ID, value); err != nil {
			return errors.New(errors.InternalError, "encode greenhouse question "+question.ID+": "+err.Error(), errors.CatInternal, false, err)
		}
	}
	return nil
}

func writeFilePart(writer *multipart.Writer, name string, attachment *domain.Attachment) error {
	data, err := os.ReadFile(attachment.Path)
	if err != nil {
		return errors.New(errors.ApplicationIncomplete, fmt.Sprintf("%s file %s is not readable", name, attachment.Path), errors.CatValidation, false, err)
	}
	filename := strings.TrimSpace(attachment.Filename)
	if filename == "" {
		filename = filepath.Base(attachment.Path)
	}
	contentType := strings.TrimSpace(attachment.ContentType)
	if contentType == "" {
		contentType = artifact.ContentTypeFor(filename)
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", fmt.Sprintf("form-data; name=%q; filename=%q", sanitizePart(name), sanitizePart(filename)))
	header.Set("Content-Type", contentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return errors.New(errors.InternalError, "encode greenhouse file "+name+": "+err.Error(), errors.CatInternal, false, err)
	}
	if _, err := part.Write(data); err != nil {
		return errors.New(errors.InternalError, "encode greenhouse file "+name+": "+err.Error(), errors.CatInternal, false, err)
	}
	return nil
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
