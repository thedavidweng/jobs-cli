package voyager

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

var errInvalidJSON = errors.New("invalid JSON")

type jsonParser struct {
	raw []byte
	pos int
}

type searchCard struct {
	reference             string
	referenceStart        int
	referenceEnd          int
	entityURN             string
	jobPostingURN         string
	jobPostingEntityURN   string
	jobPostingTitle       string
	title                 string
	nestedJobPostingTitle string
	employer              string
	formattedLocation     string
	secondaryLocation     string
}

type searchParseState struct {
	elements  []searchCard
	entities  []searchCard
	entityMap map[string]int
	total     int
	found     bool
}

func parseSearch(raw []byte) ([]domain.Job, int, error) {
	parser := &jsonParser{raw: raw}
	state := &searchParseState{entities: make([]searchCard, 0, 25)}
	err := parser.consumeObject(func(key []byte) error {
		switch {
		case bytes.Equal(key, []byte("data")):
			return parser.parseSearchData(state)
		case bytes.Equal(key, []byte("included")):
			return parser.parseIncluded(state)
		default:
			return parser.skipValue()
		}
	})
	if err != nil || !parser.atEnd() {
		return nil, 0, joberrors.New(joberrors.APISchemaChanged, "invalid LinkedIn Voyager search response", joberrors.CatAPI, false, errInvalidJSON)
	}
	if !state.found {
		return nil, 0, joberrors.New(joberrors.APISchemaChanged, "LinkedIn Voyager search response had no job collection", joberrors.CatAPI, false, nil)
	}
	jobs := make([]domain.Job, 0, len(state.elements))
	for position := range state.elements {
		card := &state.elements[position]
		if card.reference != "" || card.referenceEnd > card.referenceStart {
			resolved, ok := resolveSearchReference(state, raw, card, position)
			if !ok {
				return nil, 0, joberrors.New(joberrors.APISchemaChanged, "LinkedIn Voyager job card could not be parsed", joberrors.CatAPI, false, nil)
			}
			card = resolved
		}
		id := jobID(first(card.jobPostingEntityURN, card.entityURN, card.jobPostingURN))
		if id == "" {
			return nil, 0, joberrors.New(joberrors.APISchemaChanged, "LinkedIn Voyager job card could not be parsed", joberrors.CatAPI, false, nil)
		}
		job := domain.NewJob(domain.SourceLinkedIn, id)
		job.Title = first(card.jobPostingTitle, card.title, card.nestedJobPostingTitle)
		job.Employer = card.employer
		job.Location = first(card.secondaryLocation, card.formattedLocation)
		job.Remote = containsRemoteFold(job.Location)
		if job.Remote {
			job.Workplace = domain.WorkplaceRemote
		}
		job.SourceURL = "https://www.linkedin.com/jobs/view/" + id
		job.ApplicationURL = job.SourceURL
		jobs = append(jobs, job)
	}
	return jobs, state.total, nil
}

func resolveSearchReference(state *searchParseState, raw []byte, card *searchCard, position int) (*searchCard, bool) {
	if position < len(state.entities) {
		candidate := &state.entities[position]
		if card.reference != "" {
			if candidate.entityURN == card.reference {
				return &state.entities[position], true
			}
		} else if candidate.entityURN == string(raw[card.referenceStart:card.referenceEnd]) {
			return &state.entities[position], true
		}
	}
	if state.entityMap == nil {
		state.entityMap = make(map[string]int, len(state.entities))
		for index := range state.entities {
			state.entityMap[state.entities[index].entityURN] = index
		}
	}
	if card.reference != "" {
		index, ok := state.entityMap[card.reference]
		if !ok {
			return nil, false
		}
		return &state.entities[index], true
	}
	index, ok := state.entityMap[string(raw[card.referenceStart:card.referenceEnd])]
	if !ok {
		return nil, false
	}
	return &state.entities[index], true
}

func (p *jsonParser) parseSearchData(state *searchParseState) error {
	if p.peek() != '{' {
		return p.skipValue()
	}
	return p.consumeObject(func(_ []byte) error {
		if p.peek() != '{' {
			return p.skipValue()
		}
		var elements []searchCard
		total := 0
		err := p.consumeObject(func(key []byte) error {
			switch {
			case bytes.Equal(key, []byte("elements")):
				var err error
				elements, err = p.parseSearchElements()
				return err
			case bytes.Equal(key, []byte("paging")):
				var err error
				total, err = p.parsePagingTotal()
				return err
			default:
				return p.skipValue()
			}
		})
		if err != nil {
			return err
		}
		if (elements != nil || total > 0) && !state.found {
			state.elements, state.total, state.found = elements, total, true
		}
		return nil
	})
}

func (p *jsonParser) parseSearchElements() ([]searchCard, error) {
	if p.peek() != '[' {
		return nil, p.skipValue()
	}
	elements := make([]searchCard, 0, 25)
	p.pos++
	if p.consume(']') {
		return elements, nil
	}
	for {
		card, err := p.parseSearchCardValue()
		if err != nil {
			return nil, err
		}
		elements = append(elements, card)
		if p.consume(',') {
			continue
		}
		if !p.consume(']') {
			return nil, errInvalidJSON
		}
		return elements, nil
	}
}

func (p *jsonParser) parseIncluded(state *searchParseState) error {
	if p.peek() != '[' {
		return p.skipValue()
	}
	p.pos++
	if p.consume(']') {
		return nil
	}
	for {
		if p.peek() == '{' {
			card, err := p.parseSearchCard()
			if err != nil {
				return err
			}
			if card.entityURN != "" {
				state.entities = append(state.entities, card)
			}
		} else if err := p.skipValue(); err != nil {
			return err
		}
		if p.consume(',') {
			continue
		}
		if !p.consume(']') {
			return errInvalidJSON
		}
		return nil
	}
}

func (p *jsonParser) parseSearchCardValue() (searchCard, error) {
	if p.peek() == '"' {
		start, end, escaped, err := p.parseStringToken()
		if err != nil {
			return searchCard{}, err
		}
		if escaped {
			reference, err := decodeEscapedJSONString(p.raw, start, end)
			return searchCard{reference: reference}, err
		}
		return searchCard{referenceStart: start, referenceEnd: end}, nil
	}
	if p.peek() != '{' {
		return searchCard{}, p.skipValue()
	}
	objectStart := p.pos
	p.pos++
	key, err := p.parseKey()
	if err == nil && len(key) > 0 && key[0] == '*' && p.consume(':') && p.peek() == '"' {
		start, end, escaped, stringErr := p.parseStringToken()
		if stringErr == nil && p.consume('}') {
			if escaped {
				reference, decodeErr := decodeEscapedJSONString(p.raw, start, end)
				return searchCard{reference: reference}, decodeErr
			}
			return searchCard{referenceStart: start, referenceEnd: end}, nil
		}
	}
	p.pos = objectStart
	return p.parseSearchCard()
}

func (p *jsonParser) parseSearchCard() (searchCard, error) {
	var card searchCard
	var nested [3]searchCard
	var hasNested [3]bool
	if !p.consume('{') {
		return card, errInvalidJSON
	}
	if p.consume('}') {
		return card, nil
	}
	for {
		key, err := p.parseKey()
		if err != nil {
			return card, err
		}
		if !p.consume(':') {
			return card, errInvalidJSON
		}
		switch {
		case len(key) > 0 && key[0] == '*':
			if p.peek() != '"' {
				if err := p.skipValue(); err != nil {
					return card, err
				}
				break
			}
			start, end, escaped, err := p.parseStringToken()
			if err != nil {
				return card, err
			}
			if escaped {
				card.reference, err = decodeEscapedJSONString(p.raw, start, end)
			} else {
				card.referenceStart, card.referenceEnd = start, end
			}
			if err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("entityUrn")):
			value, err := p.parseNullableString()
			card.entityURN = value
			if err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("title")):
			value, err := p.parseNullableString()
			card.title = value
			if err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("formattedLocation")):
			value, err := p.parseNullableString()
			card.formattedLocation = value
			if err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("jobPostingUrn")):
			value, err := p.parseNullableString()
			card.jobPostingURN = value
			if err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("jobPostingTitle")):
			value, err := p.parseNullableString()
			card.jobPostingTitle = value
			if err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("primaryDescription")):
			value, err := p.parseTextObject()
			card.employer = value
			if err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("secondaryDescription")):
			value, err := p.parseTextObject()
			card.secondaryLocation = value
			if err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("jobPosting")):
			urn, title, reference, err := p.parsePostingValue()
			card.jobPostingEntityURN = urn
			card.nestedJobPostingTitle = title
			if reference != "" {
				card.reference = reference
			}
			if err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("jobCardUnion")):
			if err := p.parseNestedSearchCard(&nested[0], &hasNested[0]); err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("jobCard")):
			if err := p.parseNestedSearchCard(&nested[1], &hasNested[1]); err != nil {
				return card, err
			}
		case bytes.Equal(key, []byte("jobPostingCard")):
			if err := p.parseNestedSearchCard(&nested[2], &hasNested[2]); err != nil {
				return card, err
			}
		default:
			if err := p.skipValue(); err != nil {
				return card, err
			}
		}
		if p.consume(',') {
			continue
		}
		if !p.consume('}') {
			return card, errInvalidJSON
		}
		break
	}
	for i := range nested {
		if hasNested[i] {
			return nested[i], nil
		}
	}
	return card, nil
}

func (p *jsonParser) parseNestedSearchCard(card *searchCard, present *bool) error {
	if p.peek() != '{' && p.peek() != '"' {
		return p.skipValue()
	}
	value, err := p.parseSearchCardValue()
	if err != nil {
		return err
	}
	*card, *present = value, true
	return nil
}

func (p *jsonParser) parsePostingValue() (urn, title, reference string, err error) {
	if p.peek() == '"' {
		reference, err = p.parseString()
		return "", "", reference, err
	}
	if p.peek() != '{' {
		return "", "", "", p.skipValue()
	}
	err = p.consumeObject(func(key []byte) error {
		switch {
		case bytes.Equal(key, []byte("entityUrn")):
			value, err := p.parseNullableString()
			urn = value
			return err
		case bytes.Equal(key, []byte("title")):
			value, err := p.parseNullableString()
			title = value
			return err
		default:
			return p.skipValue()
		}
	})
	return urn, title, "", err
}

func (p *jsonParser) parseTextObject() (string, error) {
	if p.peek() != '{' {
		return "", p.skipValue()
	}
	var text string
	err := p.consumeObject(func(key []byte) error {
		if bytes.Equal(key, []byte("text")) {
			value, err := p.parseNullableString()
			text = value
			return err
		}
		return p.skipValue()
	})
	return text, err
}

func (p *jsonParser) parsePagingTotal() (int, error) {
	if p.peek() != '{' {
		return 0, p.skipValue()
	}
	total := 0
	err := p.consumeObject(func(key []byte) error {
		if bytes.Equal(key, []byte("total")) {
			value, err := p.parseInt()
			total = value
			return err
		}
		return p.skipValue()
	})
	return total, err
}

func (p *jsonParser) consumeObject(member func(key []byte) error) error {
	if !p.consume('{') {
		return errInvalidJSON
	}
	if p.consume('}') {
		return nil
	}
	for {
		key, err := p.parseKey()
		if err != nil {
			return err
		}
		if !p.consume(':') {
			return errInvalidJSON
		}
		if err := member(key); err != nil {
			return err
		}
		if p.consume(',') {
			continue
		}
		if !p.consume('}') {
			return errInvalidJSON
		}
		return nil
	}
}

func (p *jsonParser) consumeArray(element func() error) error {
	if !p.consume('[') {
		return errInvalidJSON
	}
	if p.consume(']') {
		return nil
	}
	for {
		if err := element(); err != nil {
			return err
		}
		if p.consume(',') {
			continue
		}
		if !p.consume(']') {
			return errInvalidJSON
		}
		return nil
	}
}

func (p *jsonParser) parseKey() ([]byte, error) {
	p.space()
	if p.pos >= len(p.raw) || p.raw[p.pos] != '"' {
		return nil, errInvalidJSON
	}
	start := p.pos + 1
	end, err := scanJSONStringEnd(p.raw, p.pos)
	if err != nil {
		return nil, err
	}
	p.pos = end
	return p.raw[start : end-1], nil
}

func (p *jsonParser) parseNullableString() (string, error) {
	if p.peek() != '"' {
		return "", p.skipValue()
	}
	return p.parseString()
}

func (p *jsonParser) parseStringToken() (start, end int, escaped bool, err error) {
	p.space()
	if p.pos >= len(p.raw) || p.raw[p.pos] != '"' {
		return 0, 0, false, errInvalidJSON
	}
	tokenStart := p.pos
	tokenEnd, scanErr := scanJSONStringEnd(p.raw, tokenStart)
	if scanErr != nil {
		return 0, 0, false, scanErr
	}
	p.pos = tokenEnd
	inner := p.raw[tokenStart+1 : tokenEnd-1]
	return tokenStart + 1, tokenEnd - 1, bytes.IndexByte(inner, '\\') >= 0, nil
}

func (p *jsonParser) parseString() (string, error) {
	start, end, escaped, err := p.parseStringToken()
	if err != nil {
		return "", err
	}
	if !escaped {
		return string(p.raw[start:end]), nil
	}
	return decodeEscapedJSONString(p.raw, start, end)
}

func decodeEscapedJSONString(raw []byte, start, end int) (string, error) {
	var value string
	if json.Unmarshal(raw[start-1:end+1], &value) != nil {
		return "", errInvalidJSON
	}
	return value, nil
}

func (p *jsonParser) parseInt() (int, error) {
	p.space()
	start := p.pos
	if p.pos < len(p.raw) && p.raw[p.pos] == '-' {
		p.pos++
	}
	for p.pos < len(p.raw) && p.raw[p.pos] >= '0' && p.raw[p.pos] <= '9' {
		p.pos++
	}
	if p.pos == start {
		return 0, errInvalidJSON
	}
	value := 0
	negative := p.raw[start] == '-'
	digits := start
	if negative {
		digits++
	}
	for ; digits < p.pos; digits++ {
		value = value*10 + int(p.raw[digits]-'0')
	}
	if negative {
		value = -value
	}
	return value, nil
}

func (p *jsonParser) skipValue() error {
	p.space()
	if p.pos >= len(p.raw) {
		return errInvalidJSON
	}
	switch p.raw[p.pos] {
	case '"':
		end, err := scanJSONStringEnd(p.raw, p.pos)
		if err != nil {
			return err
		}
		p.pos = end
		return nil
	case '{', '[':
		depth := 0
		inString := false
		escaped := false
		for ; p.pos < len(p.raw); p.pos++ {
			c := p.raw[p.pos]
			if inString {
				switch {
				case escaped:
					escaped = false
				case c == '\\':
					escaped = true
				case c == '"':
					inString = false
				}
				continue
			}
			switch c {
			case '"':
				inString = true
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					p.pos++
					return nil
				}
			}
		}
		return errInvalidJSON
	case 't':
		if len(p.raw)-p.pos >= 4 && string(p.raw[p.pos:p.pos+4]) == "true" {
			p.pos += 4
			return nil
		}
	case 'f':
		if len(p.raw)-p.pos >= 5 && string(p.raw[p.pos:p.pos+5]) == "false" {
			p.pos += 5
			return nil
		}
	case 'n':
		if len(p.raw)-p.pos >= 4 && string(p.raw[p.pos:p.pos+4]) == "null" {
			p.pos += 4
			return nil
		}
	default:
		start := p.pos
		for p.pos < len(p.raw) && !isJSONDelimiter(p.raw[p.pos]) {
			p.pos++
		}
		if p.pos > start {
			return nil
		}
	}
	return errInvalidJSON
}

func scanJSONStringEnd(raw []byte, position int) (int, error) {
	if position >= len(raw) || raw[position] != '"' {
		return 0, errInvalidJSON
	}
	search := position + 1
	for {
		index := bytes.IndexByte(raw[search:], '"')
		if index < 0 {
			return 0, errInvalidJSON
		}
		end := search + index
		backslashes := 0
		for i := end - 1; i >= search && raw[i] == '\\'; i-- {
			backslashes++
		}
		if backslashes%2 == 0 {
			return end + 1, nil
		}
		search = end + 1
	}
}

func (p *jsonParser) consume(c byte) bool {
	p.space()
	if p.pos < len(p.raw) && p.raw[p.pos] == c {
		p.pos++
		return true
	}
	return false
}

func (p *jsonParser) peek() byte {
	p.space()
	if p.pos >= len(p.raw) {
		return 0
	}
	return p.raw[p.pos]
}

func (p *jsonParser) space() {
	for p.pos < len(p.raw) {
		switch p.raw[p.pos] {
		case ' ', '\n', '\r', '\t':
			p.pos++
		default:
			return
		}
	}
}

func (p *jsonParser) atEnd() bool {
	p.space()
	return p.pos == len(p.raw)
}

func isJSONDelimiter(c byte) bool {
	return c == ',' || c == ']' || c == '}' || c == ' ' || c == '\n' || c == '\r' || c == '\t'
}

func containsRemoteFold(value string) bool {
	for i := 0; i+6 <= len(value); i++ {
		if foldASCII(value[i]) == 'r' && foldASCII(value[i+1]) == 'e' && foldASCII(value[i+2]) == 'm' && foldASCII(value[i+3]) == 'o' && foldASCII(value[i+4]) == 't' && foldASCII(value[i+5]) == 'e' {
			return true
		}
	}
	return false
}

func foldASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func jobID(value string) string {
	if index := strings.LastIndex(value, ":"); index >= 0 {
		value = value[index+1:]
	}
	return strings.TrimSpace(value)
}
