package indeed

import (
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf8"
	"unsafe"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

func parseSearchResponse(body []byte, marketCountry string, includeDiagnostics bool) ([]domain.Job, string, *joberrors.Error) {
	envelope, err := decodeSearchEnvelope(body)
	if err != nil {
		if failure := graphQLFailureFromBody(body); failure != nil {
			return nil, "", failure
		}
		if json.Valid(body) {
			return nil, "", schemaDrift("jobSearch payload could not be decoded: " + err.Error())
		}
		return nil, "", schemaDrift("response is not valid JSON: " + err.Error())
	}
	if failure := graphQLFailure(envelope.Errors); failure != nil {
		return nil, "", failure
	}
	if envelope.Data == nil || envelope.Data.JobSearch == nil {
		return nil, "", schemaDrift("response has no jobSearch connection")
	}
	if envelope.Data.JobSearch.PageInfo == nil {
		return nil, "", schemaDrift("jobSearch has no pageInfo object")
	}
	jobs, jerr := jobsFromResults(envelope.Data.JobSearch.Results, marketCountry, includeDiagnostics)
	if jerr != nil {
		return nil, "", jerr
	}
	nextCursor := ""
	if envelope.Data.JobSearch.PageInfo.NextCursor != nil {
		nextCursor = *envelope.Data.JobSearch.PageInfo.NextCursor
	}
	return jobs, nextCursor, nil
}

func jobsFromResults(results []searchEdge, marketCountry string, includeDiagnostics bool) ([]domain.Job, *joberrors.Error) {
	if results == nil {
		return nil, schemaDrift("jobSearch has no results array")
	}
	arena := newNormalizeArena(len(results))
	jobs := make([]domain.Job, 0, len(results))
	for index, edge := range results {
		if edge.Job == nil {
			return nil, schemaDrift(fmt.Sprintf("jobSearch result %d has no job node", index))
		}
		job, err := normalizeJobWithArena(edge.Job, marketCountry, includeDiagnostics, arena)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func parseDetailResponse(body []byte, key, marketCountry string, includeDiagnostics bool) (*domain.Job, *joberrors.Error) {
	envelope, err := decodeDetailEnvelope(body)
	if err != nil {
		if failure := graphQLFailureFromBody(body); failure != nil {
			return nil, failure
		}
		if json.Valid(body) {
			return nil, schemaDrift("jobData payload could not be decoded: " + err.Error())
		}
		return nil, schemaDrift("response is not valid JSON: " + err.Error())
	}
	if failure := graphQLFailure(envelope.Errors); failure != nil {
		return nil, failure
	}
	if envelope.Data == nil || envelope.Data.JobData == nil {
		return nil, schemaDrift("response has no jobData connection")
	}
	if envelope.Data.JobData.Results == nil {
		return nil, schemaDrift("jobData has no results array")
	}
	for index, edge := range envelope.Data.JobData.Results {
		if edge.Job == nil {
			return nil, schemaDrift(fmt.Sprintf("jobData result %d has no job node", index))
		}
		if edge.Job.Key != key {
			continue
		}
		job, err := normalizeJob(edge.Job, marketCountry, includeDiagnostics)
		if err != nil {
			return nil, err
		}
		return &job, nil
	}
	return nil, joberrors.New(
		joberrors.ResourceNotFound,
		"job "+string(domain.SourceIndeed)+":"+key+" was not found on indeed",
		joberrors.CatAPI,
		false,
		nil,
	)
}

func graphQLFailureFromBody(body []byte) *joberrors.Error {
	var envelope struct {
		Errors []graphQLError `json:"errors"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil
	}
	return graphQLFailure(envelope.Errors)
}

func graphQLFailure(errs []graphQLError) *joberrors.Error {
	if len(errs) == 0 {
		return nil
	}
	message := errs[0].Message
	if message == "" {
		message = "unknown GraphQL error"
	}
	return joberrors.New(joberrors.APIError, "indeed GraphQL error: "+message, joberrors.CatAPI, false, nil)
}

type valueArena[T any] struct {
	chunks [][]T
	used   int
}

func (a *valueArena[T]) alloc() *T {
	if len(a.chunks) == 0 || a.used == len(a.chunks[len(a.chunks)-1]) {
		a.chunks = append(a.chunks, make([]T, 32))
		a.used = 0
	}
	value := &a.chunks[len(a.chunks)-1][a.used]
	a.used++
	return value
}

type nodeArena struct {
	strings           valueArena[string]
	int64s            valueArena[int64]
	float64s          valueArena[float64]
	searchPayloads    valueArena[searchPayload]
	searchConnections valueArena[searchConnection]
	detailPayloads    valueArena[detailPayload]
	detailConnections valueArena[detailConnection]
	pageInfos         valueArena[pageInfo]
	jobs              valueArena[jobNode]
	descriptions      valueArena[descriptionNode]
	locations         valueArena[locationNode]
	formatted         valueArena[formattedLocation]
	compensations     valueArena[compensationNode]
	estimated         valueArena[estimatedNode]
	salaries          valueArena[salaryNode]
	salaryRanges      valueArena[salaryRangeNode]
	employers         valueArena[employerNode]
	dossiers          valueArena[dossierNode]
	dossierLinks      valueArena[dossierLinksNode]
	recruits          valueArena[recruitNode]
}

type jsonScanner struct {
	data  []byte
	pos   int
	last  byte
	arena *nodeArena
}

func decodeSearchEnvelope(body []byte) (*searchGraphQLResponse, error) {
	s := &jsonScanner{data: body, arena: &nodeArena{}}
	out := &searchGraphQLResponse{}
	err := s.object(func(key string) error {
		switch key {
		case "data":
			if s.null() {
				return nil
			}
			payload, err := s.searchPayload()
			if err != nil {
				return err
			}
			out.Data = payload
		case "errors":
			errs, err := s.errors()
			if err != nil {
				return err
			}
			out.Errors = errs
		default:
			return s.skipValue()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.finish(); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeDetailEnvelope(body []byte) (*detailGraphQLResponse, error) {
	s := &jsonScanner{data: body, arena: &nodeArena{}}
	out := &detailGraphQLResponse{}
	err := s.object(func(key string) error {
		switch key {
		case "data":
			if s.null() {
				return nil
			}
			payload, err := s.detailPayload()
			if err != nil {
				return err
			}
			out.Data = payload
		case "errors":
			errs, err := s.errors()
			if err != nil {
				return err
			}
			out.Errors = errs
		default:
			return s.skipValue()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.finish(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *jsonScanner) searchPayload() (*searchPayload, error) {
	out := s.arena.searchPayloads.alloc()
	err := s.object(func(key string) error {
		if key != "jobSearch" {
			return s.skipValue()
		}
		if s.null() {
			return nil
		}
		conn, err := s.searchConnection()
		if err != nil {
			return err
		}
		out.JobSearch = conn
		return nil
	})
	return out, err
}

func (s *jsonScanner) searchConnection() (*searchConnection, error) {
	out := s.arena.searchConnections.alloc()
	err := s.object(func(key string) error {
		switch key {
		case "pageInfo":
			if s.null() {
				return nil
			}
			page, err := s.pageInfo()
			if err != nil {
				return err
			}
			out.PageInfo = page
		case "results":
			results, err := s.results()
			if err != nil {
				return err
			}
			out.Results = results
		default:
			return s.skipValue()
		}
		return nil
	})
	return out, err
}

func (s *jsonScanner) detailPayload() (*detailPayload, error) {
	out := s.arena.detailPayloads.alloc()
	err := s.object(func(key string) error {
		if key != "jobData" {
			return s.skipValue()
		}
		if s.null() {
			return nil
		}
		conn, err := s.detailConnection()
		if err != nil {
			return err
		}
		out.JobData = conn
		return nil
	})
	return out, err
}

func (s *jsonScanner) detailConnection() (*detailConnection, error) {
	out := s.arena.detailConnections.alloc()
	err := s.object(func(key string) error {
		if key != "results" {
			return s.skipValue()
		}
		results, err := s.results()
		if err != nil {
			return err
		}
		out.Results = results
		return nil
	})
	return out, err
}

func (s *jsonScanner) pageInfo() (*pageInfo, error) {
	out := s.arena.pageInfos.alloc()
	err := s.object(func(key string) error {
		if key != "nextCursor" {
			return s.skipValue()
		}
		value, present, err := s.optionalString()
		if err != nil {
			return err
		}
		if present {
			out.NextCursor = value
		}
		return nil
	})
	return out, err
}

func (s *jsonScanner) results() ([]searchEdge, error) {
	if s.null() {
		return nil, nil
	}
	if err := s.expect('['); err != nil {
		return nil, err
	}
	out := make([]searchEdge, 0)
	s.space()
	if s.consume(']') {
		return out, nil
	}
	for {
		edge, err := s.searchEdge()
		if err != nil {
			return nil, err
		}
		out = append(out, edge)
		if err := s.endOrNext(']'); err != nil {
			return nil, err
		}
		if s.last == ']' {
			return out, nil
		}
	}
}

func (s *jsonScanner) searchEdge() (searchEdge, error) {
	var out searchEdge
	err := s.object(func(key string) error {
		if key != "job" {
			return s.skipValue()
		}
		if s.null() {
			return nil
		}
		job, err := s.job()
		if err != nil {
			return err
		}
		out.Job = job
		return nil
	})
	return out, err
}

func (s *jsonScanner) job() (*jobNode, error) {
	out := s.arena.jobs.alloc()
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "key":
			out.Key, err = s.stringValue()
		case "title":
			out.Title, err = s.stringValue()
		case "datePublished":
			out.DatePublished, err = s.optionalInt64()
		case "description":
			out.Description, err = s.optionalObject(s.description)
		case "location":
			out.Location, err = s.optionalObject(s.location)
		case "compensation":
			out.Compensation, err = s.optionalObject(s.compensation)
		case "attributes":
			out.Attributes, err = s.attributes()
		case "employer":
			out.Employer, err = s.optionalObject(s.employer)
		case "recruit":
			out.Recruit, err = s.optionalObject(s.recruit)
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) description() (*descriptionNode, error) {
	out := s.arena.descriptions.alloc()
	err := s.object(func(key string) error {
		if key != "html" {
			return s.skipValue()
		}
		value, present, err := s.optionalString()
		if err != nil {
			return err
		}
		if present {
			out.HTML = value
		}
		return nil
	})
	return out, err
}

func (s *jsonScanner) location() (*locationNode, error) {
	out := s.arena.locations.alloc()
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "countryCode":
			out.CountryCode, err = s.optionalStringValue()
		case "formatted":
			out.Formatted, err = s.optionalObject(s.formattedLocation)
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) formattedLocation() (*formattedLocation, error) {
	out := s.arena.formatted.alloc()
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "short":
			out.Short, err = s.optionalStringValue()
		case "long":
			out.Long, err = s.optionalStringValue()
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) compensation() (*compensationNode, error) {
	out := s.arena.compensations.alloc()
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "estimated":
			out.Estimated, err = s.optionalObject(s.estimated)
		case "baseSalary":
			out.BaseSalary, err = s.optionalObject(s.salary)
		case "currencyCode":
			out.CurrencyCode, err = s.optionalStringValue()
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) estimated() (*estimatedNode, error) {
	out := s.arena.estimated.alloc()
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "currencyCode":
			out.CurrencyCode, err = s.optionalStringValue()
		case "baseSalary":
			out.BaseSalary, err = s.optionalObject(s.salary)
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) salary() (*salaryNode, error) {
	out := s.arena.salaries.alloc()
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "unitOfWork":
			out.UnitOfWork, err = s.optionalStringValue()
		case "range":
			out.Range, err = s.optionalObject(s.salaryRange)
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) salaryRange() (*salaryRangeNode, error) {
	out := s.arena.salaryRanges.alloc()
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "min":
			out.Min, err = s.optionalFloat64()
		case "max":
			out.Max, err = s.optionalFloat64()
		case "value":
			out.Value, err = s.optionalFloat64()
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) attributes() ([]attributeNode, error) {
	if s.null() {
		return nil, nil
	}
	if err := s.expect('['); err != nil {
		return nil, err
	}
	out := make([]attributeNode, 0)
	s.space()
	if s.consume(']') {
		return out, nil
	}
	for {
		attr, err := s.attribute()
		if err != nil {
			return nil, err
		}
		out = append(out, attr)
		if err := s.endOrNext(']'); err != nil {
			return nil, err
		}
		if s.last == ']' {
			return out, nil
		}
	}
}

func (s *jsonScanner) attribute() (attributeNode, error) {
	var out attributeNode
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "key":
			out.Key, err = s.stringValue()
		case "label":
			out.Label, err = s.stringValue()
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) employer() (*employerNode, error) {
	out := s.arena.employers.alloc()
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "name":
			out.Name, err = s.optionalStringValue()
		case "relativeCompanyPageUrl":
			out.RelativeCompanyPageURL, err = s.optionalStringValue()
		case "dossier":
			out.Dossier, err = s.optionalObject(s.dossier)
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) dossier() (*dossierNode, error) {
	out := s.arena.dossiers.alloc()
	err := s.object(func(key string) error {
		if key != "links" {
			return s.skipValue()
		}
		var err error
		out.Links, err = s.optionalObject(s.dossierLinks)
		return err
	})
	return out, err
}

func (s *jsonScanner) dossierLinks() (*dossierLinksNode, error) {
	out := s.arena.dossierLinks.alloc()
	err := s.object(func(key string) error {
		if key != "corporateWebsite" {
			return s.skipValue()
		}
		var err error
		out.CorporateWebsite, err = s.optionalStringValue()
		return err
	})
	return out, err
}

func (s *jsonScanner) recruit() (*recruitNode, error) {
	out := s.arena.recruits.alloc()
	err := s.object(func(key string) error {
		var err error
		switch key {
		case "viewJobUrl":
			out.ViewJobURL, err = s.optionalStringValue()
		case "detailedSalary":
			out.DetailedSalary, err = s.optionalStringValue()
		default:
			err = s.skipValue()
		}
		return err
	})
	return out, err
}

func (s *jsonScanner) errors() ([]graphQLError, error) {
	if s.null() {
		return nil, nil
	}
	if err := s.expect('['); err != nil {
		return nil, err
	}
	out := make([]graphQLError, 0)
	s.space()
	if s.consume(']') {
		return out, nil
	}
	for {
		var item graphQLError
		err := s.object(func(key string) error {
			if key != "message" {
				return s.skipValue()
			}
			var err error
			item.Message, err = s.stringValue()
			return err
		})
		if err != nil {
			return nil, err
		}
		out = append(out, item)
		if err := s.endOrNext(']'); err != nil {
			return nil, err
		}
		if s.last == ']' {
			return out, nil
		}
	}
}

func (s *jsonScanner) optionalObject[T any](parse func() (T, error)) (T, error) {
	var zero T
	if s.null() {
		return zero, nil
	}
	return parse()
}

func (s *jsonScanner) stringValue() (string, error) {
	if s.null() {
		return "", nil
	}
	return s.string()
}

func (s *jsonScanner) optionalStringValue() (*string, error) {
	value, present, err := s.optionalString()
	if err != nil || !present {
		return nil, err
	}
	return value, nil
}

func (s *jsonScanner) optionalString() (valueOut *string, present bool, err error) {
	if s.null() {
		return nil, false, nil
	}
	value, err := s.string()
	if err != nil {
		return nil, false, err
	}
	out := s.arena.strings.alloc()
	*out = value
	return out, true, nil
}

func (s *jsonScanner) optionalInt64() (*int64, error) {
	if s.null() {
		return nil, nil
	}
	raw, err := s.number()
	if err != nil {
		return nil, err
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid integer at byte %d", s.pos)
	}
	out := s.arena.int64s.alloc()
	*out = value
	return out, nil
}

func (s *jsonScanner) optionalFloat64() (*float64, error) {
	if s.null() {
		return nil, nil
	}
	raw, err := s.number()
	if err != nil {
		return nil, err
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid number at byte %d", s.pos)
	}
	out := s.arena.float64s.alloc()
	*out = value
	return out, nil
}

func (s *jsonScanner) object(field func(string) error) error {
	if err := s.expect('{'); err != nil {
		return err
	}
	s.space()
	if s.consume('}') {
		return nil
	}
	for {
		key, err := s.string()
		if err != nil {
			return err
		}
		if err := s.expect(':'); err != nil {
			return err
		}
		if err := field(key); err != nil {
			return err
		}
		if err := s.endOrNext('}'); err != nil {
			return err
		}
		if s.last == '}' {
			return nil
		}
	}
}

func (s *jsonScanner) skipValue() error {
	s.space()
	if s.pos >= len(s.data) {
		return fmt.Errorf("unexpected end of JSON input")
	}
	switch s.data[s.pos] {
	case '{':
		return s.object(func(string) error { return s.skipValue() })
	case '[':
		if err := s.expect('['); err != nil {
			return err
		}
		s.space()
		if s.consume(']') {
			return nil
		}
		for {
			if err := s.skipValue(); err != nil {
				return err
			}
			if err := s.endOrNext(']'); err != nil {
				return err
			}
			if s.last == ']' {
				return nil
			}
		}
	case '"':
		_, err := s.string()
		return err
	case 'n':
		if !s.null() {
			return fmt.Errorf("invalid literal at byte %d", s.pos)
		}
		return nil
	case 't':
		return s.literal("true")
	case 'f':
		return s.literal("false")
	default:
		_, err := s.number()
		return err
	}
}

func (s *jsonScanner) string() (string, error) {
	if err := s.expect('"'); err != nil {
		return "", err
	}
	start := s.pos
	escaped := false
	for s.pos < len(s.data) {
		c := s.data[s.pos]
		switch {
		case c == '"':
			raw := s.data[start:s.pos]
			s.pos++
			if !escaped && utf8.Valid(raw) {
				return zeroCopyString(raw), nil
			}
			quoted := s.data[start-1 : s.pos]
			var out string
			if err := json.Unmarshal(quoted, &out); err != nil {
				return "", err
			}
			return out, nil
		case c == '\\':
			escaped = true
			s.pos += 2
		case c < 0x20:
			return "", fmt.Errorf("invalid control character in string at byte %d", s.pos)
		default:
			s.pos++
		}
	}
	return "", fmt.Errorf("unexpected end of JSON input")
}

func zeroCopyString(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	return unsafe.String(unsafe.SliceData(raw), len(raw))
}

func (s *jsonScanner) number() (string, error) {
	s.space()
	start := s.pos
	if s.pos < len(s.data) && s.data[s.pos] == '-' {
		s.pos++
	}
	if s.pos >= len(s.data) {
		return "", fmt.Errorf("unexpected end of JSON input")
	}
	if s.data[s.pos] == '0' {
		s.pos++
	} else {
		if s.data[s.pos] < '1' || s.data[s.pos] > '9' {
			return "", fmt.Errorf("invalid number at byte %d", start)
		}
		for s.pos < len(s.data) && s.data[s.pos] >= '0' && s.data[s.pos] <= '9' {
			s.pos++
		}
	}
	if s.pos < len(s.data) && s.data[s.pos] == '.' {
		s.pos++
		if s.pos >= len(s.data) || s.data[s.pos] < '0' || s.data[s.pos] > '9' {
			return "", fmt.Errorf("invalid number at byte %d", start)
		}
		for s.pos < len(s.data) && s.data[s.pos] >= '0' && s.data[s.pos] <= '9' {
			s.pos++
		}
	}
	if s.pos < len(s.data) && (s.data[s.pos] == 'e' || s.data[s.pos] == 'E') {
		s.pos++
		if s.pos < len(s.data) && (s.data[s.pos] == '+' || s.data[s.pos] == '-') {
			s.pos++
		}
		if s.pos >= len(s.data) || s.data[s.pos] < '0' || s.data[s.pos] > '9' {
			return "", fmt.Errorf("invalid number at byte %d", start)
		}
		for s.pos < len(s.data) && s.data[s.pos] >= '0' && s.data[s.pos] <= '9' {
			s.pos++
		}
	}
	return string(s.data[start:s.pos]), nil
}

func (s *jsonScanner) literal(want string) error {
	if len(s.data)-s.pos < len(want) || string(s.data[s.pos:s.pos+len(want)]) != want {
		return fmt.Errorf("invalid literal at byte %d", s.pos)
	}
	s.pos += len(want)
	return nil
}

func (s *jsonScanner) null() bool {
	s.space()
	if len(s.data)-s.pos >= 4 && string(s.data[s.pos:s.pos+4]) == "null" {
		s.pos += 4
		return true
	}
	return false
}

func (s *jsonScanner) space() {
	for s.pos < len(s.data) {
		switch s.data[s.pos] {
		case ' ', '\t', '\n', '\r':
			s.pos++
		default:
			return
		}
	}
}

func (s *jsonScanner) expect(want byte) error {
	s.space()
	if s.pos >= len(s.data) {
		return fmt.Errorf("unexpected end of JSON input")
	}
	if s.data[s.pos] != want {
		return fmt.Errorf("expected %q at byte %d", want, s.pos)
	}
	s.pos++
	return nil
}

func (s *jsonScanner) consume(want byte) bool {
	s.space()
	if s.pos < len(s.data) && s.data[s.pos] == want {
		s.pos++
		return true
	}
	return false
}

func (s *jsonScanner) endOrNext(end byte) error {
	s.space()
	if s.pos >= len(s.data) {
		return fmt.Errorf("unexpected end of JSON input")
	}
	if s.data[s.pos] == end {
		s.last = end
		s.pos++
		return nil
	}
	if s.data[s.pos] != ',' {
		return fmt.Errorf("expected %q or comma at byte %d", end, s.pos)
	}
	s.last = ','
	s.pos++
	return nil
}

func (s *jsonScanner) finish() error {
	s.space()
	if s.pos != len(s.data) {
		return fmt.Errorf("unexpected trailing data at byte %d", s.pos)
	}
	return nil
}
