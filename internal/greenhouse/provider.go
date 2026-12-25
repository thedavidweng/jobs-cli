package greenhouse

import (
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	"github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

const (
	baseURL      = "https://boards-api.greenhouse.io"
	userAgent    = "jobs-cli"
	fileField    = "file"
	errorSnippet = 300
)

type Provider struct {
	Client *http.Client
	Board  string
	APIKey string
}

func NewProvider(client *http.Client) domain.ApplyProvider {
	return &Provider{Client: client}
}

func NewAuthorizedProvider(client *http.Client, board, key string) domain.ApplyProvider {
	return &Provider{Client: client, Board: board, APIKey: key}
}

type BoardJob struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Location  string `json:"location,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	URL       string `json:"url,omitempty"`
}

func (p *Provider) Capabilities() domain.Capabilities {
	return domain.Capabilities{Inspect: true, Prepare: true, NativeSubmit: p.APIKey != "" && p.Board != "", AuthRequired: true}
}

func (p *Provider) ListBoardJobs(ctx context.Context, token string) ([]BoardJob, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New(errors.ATSResolutionFailed, "greenhouse board token is required", errors.CatAPI, false, nil)
	}
	var payload boardJobsResponse
	if err := p.getJSON(ctx, baseURL+"/v1/boards/"+url.PathEscape(token)+"/jobs", &payload); err != nil {
		return nil, err
	}
	jobs := make([]BoardJob, 0, len(payload.Jobs))
	for _, item := range payload.Jobs {
		jobs = append(jobs, BoardJob{
			ID:        identifier(item.ID),
			Title:     item.Title,
			Location:  item.Location.Name,
			UpdatedAt: item.UpdatedAt,
			URL:       item.AbsoluteURL,
		})
	}
	return jobs, nil
}

func (p *Provider) Inspect(ctx context.Context, req *domain.InspectRequest) (*domain.ApplicationInspection, error) {
	if req == nil {
		return nil, errors.New(errors.InternalError, "greenhouse inspect requires a request", errors.CatInternal, false, nil)
	}
	token, jobID, err := boardIdentifiers(&req.Target)
	if err != nil {
		return nil, err
	}
	detail, err := p.fetchJob(ctx, token, jobID)
	if err != nil {
		return nil, err
	}
	target := req.Target
	if target.BoardToken == "" {
		target.BoardToken = token
	}
	if target.ProviderJobID == "" {
		target.ProviderJobID = jobID
	}
	if target.URL == "" {
		target.URL = detail.AbsoluteURL
	}
	fields, questions, acceptsResume, acceptsCover := normalizeQuestions(detail.Questions)
	inspection := &domain.ApplicationInspection{
		Provider:           domain.ProviderGreenhouse,
		Application:        target,
		Fields:             fields,
		Questions:          questions,
		AcceptsResume:      acceptsResume,
		AcceptsCoverLetter: acceptsCover,
		Capabilities:       p.Capabilities(),
	}
	inspection.Fingerprint = domain.Fingerprint(&target, fields, questions)
	return inspection, nil
}

func (p *Provider) Submit(ctx context.Context, req *domain.SubmitRequest) (*domain.SubmissionResult, error) {
	if req == nil {
		return nil, errors.New(errors.InternalError, "greenhouse submit requires a request", errors.CatInternal, false, nil)
	}
	token, jobID, err := boardIdentifiers(&req.Target)
	if err != nil {
		return nil, err
	}
	if p.APIKey == "" || p.Board != token {
		return nil, errors.New(errors.AuthRequired, "Greenhouse submission requires an employer Job Board API key scoped to board "+token, errors.CatAuth, false, nil)
	}
	var normalizedFields []domain.ApplicationField
	var normalizedQuestions []domain.ApplicationQuestion
	var acceptsResume, acceptsCover bool
	if inspectionReusable(req.Inspection, &req.Target, &req.Artifact) {
		normalizedFields = req.Inspection.Fields
		normalizedQuestions = req.Inspection.Questions
		acceptsResume = req.Inspection.AcceptsResume
		acceptsCover = req.Inspection.AcceptsCoverLetter
	} else {
		detail, err := p.fetchJob(ctx, token, jobID)
		if err != nil {
			return nil, err
		}
		normalizedFields, normalizedQuestions, acceptsResume, acceptsCover = normalizeQuestions(detail.Questions)
	}

	ops, err := planApplication(&req.Artifact, normalizedFields, normalizedQuestions, acceptsResume, acceptsCover)
	if err != nil {
		return nil, err
	}

	pipeReader, pipeWriter := io.Pipe()
	writer := multipart.NewWriter(pipeWriter)
	encoded := make(chan error, 1)
	go func() {
		defer closeOps(ops)
		err := writePlan(writer, ops)
		if err == nil {
			if closeErr := writer.Close(); closeErr != nil {
				err = errors.New(errors.InternalError, "encode greenhouse application: "+closeErr.Error(), errors.CatInternal, false, closeErr)
			}
		}
		if err != nil {
			_ = pipeWriter.CloseWithError(err)
		} else {
			_ = pipeWriter.Close()
		}
		encoded <- err
	}()

	endpoint := baseURL + "/v1/boards/" + url.PathEscape(token) + "/jobs/" + url.PathEscape(jobID)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pipeReader)
	if err != nil {
		_ = pipeReader.Close()
		drainEncoded(encoded)
		return nil, errors.New(errors.InternalError, "build greenhouse submission request: "+err.Error(), errors.CatInternal, false, err)
	}
	httpReq.SetBasicAuth(p.APIKey, "")
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", userAgent)

	resp, err := p.client().Do(httpReq)
	if err != nil {
		_ = pipeReader.Close()
		drainEncoded(encoded)
		return nil, errors.New(errors.NetworkUnreachable,
			"greenhouse submission failed in transit and was not retried; the application may or may not have been received",
			errors.CatNetwork, false, err)
	}
	defer resp.Body.Close()
	_ = pipeReader.Close()
	encodeErr := <-encoded
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, responseError(resp, "greenhouse submission")
	}
	if encodeErr != nil {
		return nil, encodeErr
	}
	return parseReceipt(resp)
}

func drainEncoded(encoded <-chan error) {
	<-encoded //nolint:errcheck // drained intentionally; the result is decided by the response path
}

func inspectionReusable(inspection *domain.ApplicationInspection, target *domain.ApplicationTarget, prepared *domain.ApplicationArtifact) bool {
	if inspection == nil || inspection.Provider != domain.ProviderGreenhouse {
		return false
	}
	if inspection.Fingerprint == "" || prepared.Fingerprint == "" || inspection.Fingerprint != prepared.Fingerprint {
		return false
	}
	if target.URL != "" && inspection.Application.URL != "" && target.URL != inspection.Application.URL {
		return false
	}
	tokenA, jobA, errA := boardIdentifiers(target)
	tokenB, jobB, errB := boardIdentifiers(&inspection.Application)
	if errA != nil || errB != nil {
		return false
	}
	return tokenA == tokenB && jobA == jobB
}

func (p *Provider) fetchJob(ctx context.Context, token, jobID string) (jobDetail, error) {
	query := url.Values{}
	query.Set("questions", "true")
	endpoint := baseURL + "/v1/boards/" + url.PathEscape(token) + "/jobs/" + url.PathEscape(jobID) + "?" + query.Encode()
	var detail jobDetail
	if err := p.getJSON(ctx, endpoint, &detail); err != nil {
		return jobDetail{}, err
	}
	if identifier(detail.ID) == "" {
		return jobDetail{}, schemaError("greenhouse job payload is missing an id")
	}
	return detail, nil
}

func (p *Provider) getJSON(ctx context.Context, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return errors.New(errors.InternalError, "build greenhouse request: "+err.Error(), errors.CatInternal, false, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := p.client().Do(req)
	if err != nil {
		return errors.New(errors.NetworkUnreachable, "greenhouse read request failed", errors.CatNetwork, true, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return responseError(resp, "greenhouse read")
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return schemaError("greenhouse response is not valid JSON")
	}
	return nil
}

func (p *Provider) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return http.DefaultClient
}
