package voyager

import (
	"context"
	"errors"
	"net/http"

	"github.com/thedavidweng/jobs-cli/v2/internal/config"
	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

const (
	graphQLEndpoint = "https://www.linkedin.com/voyager/api/graphql"
	searchQueryName = "JobCardsByJobSearch"
	searchQueryID   = "voyagerJobsDashJobCards.c7c69fb8e8f054fed088918d714be58a"
	detailQueryName = "JobPostingDetailSectionsByCardSectionTypesV2"
	detailQueryID   = "voyagerJobsDashJobPostingDetailSections.8195171dc4c610f8c1551eaef6546bd8"
	applyQueryName  = "JobsOnsiteApplyApplicationByJobPosting"
	applyQueryID    = "voyagerJobsDashOnsiteApplyApplication.34ac512c4fd87baec02c710aef4f563b"
)

type Source struct {
	Client   *http.Client
	Sessions *config.SessionStore
}

func NewSource(client *http.Client, sessions *config.SessionStore) domain.SourceAdapter {
	return &Source{Client: client, Sessions: sessions}
}

func (s *Source) requireSession() (*config.LinkedInSession, *joberrors.Error) {
	if s.Sessions == nil {
		return nil, sessionRequired("no LinkedIn session store configured")
	}
	session, err := s.Sessions.Load()
	if err != nil {
		if errors.Is(err, config.ErrSessionNotFound) {
			return nil, sessionRequired("LinkedIn session required for authenticated Voyager access; run `jobs-cli auth linkedin login`")
		}
		return nil, sessionRequired("stored LinkedIn session is invalid: " + err.Error() + "; run `jobs-cli auth linkedin login` or `jobs-cli auth linkedin import --from-json -`")
	}
	return session, nil
}

func sessionRequired(message string) *joberrors.Error {
	return joberrors.New(joberrors.LinkedInSessionRequired, message, joberrors.CatAuth, false, nil)
}

func (s *Source) Search(ctx context.Context, req *domain.SearchRequest) (*domain.SearchPartition, error) {
	session, err := s.requireSession()
	if err != nil {
		return nil, err
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 25
	}
	variables := searchVariables{
		keywords:        req.Keywords,
		count:           limit,
		start:           req.Offset,
		includeJobState: true,
		spellCorrection: true,
	}
	if req.Location != "" {
		geoUrn, lerr := resolveLocation(req.Location)
		if lerr != nil {
			return nil, lerr
		}
		variables.locationGeoURN = geoUrn
		variables.includeLocation = true
	}
	if req.Remote != nil && *req.Remote {
		variables.remoteOnly = true
	}
	if req.Sort != "" {
		variables.sortBy = req.Sort
	}
	raw, callErr := queryGraphQL(ctx, s.httpClient(), session, searchQueryName, searchQueryID, &variables)
	if callErr != nil {
		return nil, callErr
	}
	jobs, total, parseErr := parseSearch(raw)
	if parseErr != nil {
		return nil, parseErr
	}
	hasMore := total > req.Offset+len(jobs)
	return &domain.SearchPartition{
		Source: domain.SourceLinkedIn,
		Jobs:   jobs,
		Pagination: &domain.Pagination{
			Limit: limit, Offset: req.Offset, Total: total, HasMore: hasMore,
			Native: &domain.NativePagination{Kind: domain.PaginationOffset, Offset: req.Offset + len(jobs), Count: limit},
		},
	}, nil
}

func (s *Source) Detail(ctx context.Context, req *domain.DetailRequest) (*domain.Job, error) {
	session, err := s.requireSession()
	if err != nil {
		return nil, err
	}
	id := jobID(req.SourceJobID)
	variables := detailVariables{
		jobPostingURN:   "urn:li:fsd_jobPosting:" + id,
		includeJobState: true,
	}
	raw, callErr := queryGraphQL(ctx, s.httpClient(), session, detailQueryName, detailQueryID, &variables)
	if callErr != nil {
		return nil, callErr
	}
	return parseDetail(raw, id)
}

func (s *Source) httpClient() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return http.DefaultClient
}

type EasyApply struct {
	Available          bool
	Fields             []domain.ApplicationField
	Questions          []domain.ApplicationQuestion
	AcceptsResume      bool
	AcceptsCoverLetter bool
}

func InspectEasyApply(ctx context.Context, client *http.Client, sessions *config.SessionStore, sourceJobID string) (*EasyApply, error) {
	source := &Source{Client: client, Sessions: sessions}
	session, err := source.requireSession()
	if err != nil {
		return nil, err
	}
	variables := easyApplyVariables{jobPostingURN: "urn:li:fsd_jobPosting:" + jobID(sourceJobID)}
	raw, callErr := queryGraphQL(ctx, source.httpClient(), session, applyQueryName, applyQueryID, &variables)
	if callErr != nil {
		return nil, callErr
	}
	return parseEasyApply(raw)
}
