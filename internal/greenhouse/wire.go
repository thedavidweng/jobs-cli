package greenhouse

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	"github.com/thedavidweng/jobs-cli/v2/internal/errors"
	"github.com/thedavidweng/jobs-cli/v2/internal/httpclient"
)

func parseReceipt(resp *http.Response) (*domain.SubmissionResult, error) {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, errors.New(errors.APIError, "read greenhouse submission response: "+err.Error(), errors.CatAPI, true, err)
	}
	result := &domain.SubmissionResult{
		Provider:  domain.ProviderGreenhouse,
		Submitted: true,
		Status:    "submitted",
		Receipt:   map[string]any{},
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return result, nil
	}
	var payload submitResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, schemaError("greenhouse submission response is not valid JSON")
	}
	if id := identifier(payload.ID); id != "" {
		result.ApplicationID = id
		result.Receipt["id"] = id
	}
	if payload.Success != nil {
		result.Receipt["success"] = *payload.Success
		if !*payload.Success {
			return nil, errors.New(errors.APIError, "greenhouse did not confirm the submission", errors.CatAPI, false, nil)
		}
	}
	if payload.Status != "" {
		result.Status = payload.Status
		result.Receipt["status"] = payload.Status
	}
	if payload.ConfirmationURL != "" {
		result.ConfirmationURL = payload.ConfirmationURL
	}
	return result, nil
}

type jobDetail struct {
	ID          json.RawMessage `json:"id"`
	AbsoluteURL string          `json:"absolute_url"`
	Questions   []questionGroup `json:"questions"`
}

type locationJSON struct {
	Name string `json:"name"`
}

type questionGroup struct {
	Label    string      `json:"label"`
	Required bool        `json:"required"`
	Fields   []fieldJSON `json:"fields"`
}

type fieldJSON struct {
	Name   string       `json:"name"`
	Type   string       `json:"type"`
	Values []fieldValue `json:"values"`
}

type fieldValue struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type boardJobsResponse struct {
	Jobs []boardJobJSON `json:"jobs"`
}

type boardJobJSON struct {
	ID          json.RawMessage `json:"id"`
	Title       string          `json:"title"`
	UpdatedAt   string          `json:"updated_at"`
	AbsoluteURL string          `json:"absolute_url"`
	Location    locationJSON    `json:"location"`
}

type submitResponse struct {
	ID              json.RawMessage `json:"id"`
	Success         *bool           `json:"success"`
	Status          string          `json:"status"`
	ConfirmationURL string          `json:"confirmation_url"`
}

func responseError(resp *http.Response, operation string) error {
	message := operation + " returned HTTP " + strconv.Itoa(resp.StatusCode)
	if detail := errorDetail(resp.Body); detail != "" {
		message += ": " + detail
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return errors.New(errors.AuthRequired, message, errors.CatAuth, false, nil)
	case resp.StatusCode == http.StatusForbidden:
		return errors.New(errors.APIAccessForbidden, message, errors.CatAPI, false, nil)
	case resp.StatusCode == http.StatusNotFound:
		return errors.New(errors.ResourceNotFound, message, errors.CatAPI, false, nil)
	case resp.StatusCode == http.StatusTooManyRequests:
		return errors.NewWithRetryAfter(errors.RateLimited, message, errors.CatNetwork, true, httpclient.RetryAfter(resp, 0), nil)
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity:
		return errors.New(errors.ApplicationIncomplete, message, errors.CatValidation, false, nil)
	case resp.StatusCode >= 500:
		return errors.New(errors.APIError, message, errors.CatAPI, true, nil)
	default:
		return errors.New(errors.APIError, message, errors.CatAPI, false, nil)
	}
}

func errorDetail(body io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(body, 8<<10))
	if err != nil {
		return ""
	}
	if trimmed := strings.TrimSpace(string(data)); trimmed != "" {
		var payload struct {
			Error   string `json:"error"`
			Message string `json:"message"`
			Errors  []struct {
				Field   string `json:"field"`
				Message string `json:"message"`
			} `json:"errors"`
		}
		if json.Unmarshal(data, &payload) == nil {
			parts := make([]string, 0, len(payload.Errors)+2)
			if payload.Error != "" {
				parts = append(parts, payload.Error)
			}
			if payload.Message != "" {
				parts = append(parts, payload.Message)
			}
			for _, item := range payload.Errors {
				if item.Message != "" {
					parts = append(parts, item.Message)
				}
			}
			if len(parts) > 0 {
				return truncate(collapse(strings.Join(parts, "; ")), errorSnippet)
			}
		}
		return truncate(collapse(trimmed), errorSnippet)
	}
	return ""
}

func boardIdentifiers(target *domain.ApplicationTarget) (token, jobID string, err error) {
	if target == nil {
		return "", "", errors.New(errors.InternalError, "greenhouse requires an application target", errors.CatInternal, false, nil)
	}
	token = strings.TrimSpace(target.BoardToken)
	jobID = strings.TrimSpace(target.ProviderJobID)
	urlToken, urlJobID := parseBoardURL(target.URL)
	if token == "" {
		token = urlToken
	}
	if jobID == "" {
		jobID = urlJobID
	}
	if token == "" || jobID == "" {
		return "", "", errors.New(errors.ATSResolutionFailed, "greenhouse application target is missing the board token or job id", errors.CatAPI, false, nil)
	}
	return token, jobID, nil
}

func parseBoardURL(raw string) (token, jobID string) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", ""
	}
	segments := make([]string, 0, 6)
	for segment := range strings.SplitSeq(strings.Trim(parsed.Path, "/"), "/") {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	for i, segment := range segments {
		if segment == "jobs" && i >= 1 && i+1 < len(segments) {
			token = segments[i-1]
			jobID = segments[i+1]
			break
		}
	}
	query := parsed.Query()
	if jobID == "" {
		jobID = query.Get("gh_jid")
	}
	if token == "" {
		token = query.Get("for")
	}
	return token, jobID
}

func identifier(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if strings.HasPrefix(trimmed, `"`) {
		var value string
		if json.Unmarshal(raw, &value) == nil {
			return strings.TrimSpace(value)
		}
		return ""
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return number.String()
	}
	return ""
}

func collapse(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func truncate(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	return value[:limit] + "..."
}

func schemaError(message string) error {
	return errors.New(errors.APISchemaChanged, message, errors.CatAPI, false, nil)
}
