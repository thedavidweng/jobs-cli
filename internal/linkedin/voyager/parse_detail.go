package voyager

import (
	"bytes"
	"strings"

	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

func parseDetail(raw []byte, id string) (*domain.Job, error) {
	job := domain.NewJob(domain.SourceLinkedIn, id)
	job.SourceURL, job.ApplicationURL = "https://www.linkedin.com/jobs/view/"+id, "https://www.linkedin.com/jobs/view/"+id
	parser := &jsonParser{raw: raw}
	state := &detailScanState{job: &job}
	if err := scanDetailValue(parser, state); err != nil || !parser.atEnd() {
		return nil, joberrors.New(joberrors.APISchemaChanged, "invalid LinkedIn Voyager detail response", joberrors.CatAPI, false, errInvalidJSON)
	}
	if !state.sawCard && !state.sawDescription {
		return nil, joberrors.New(joberrors.APISchemaChanged, "LinkedIn Voyager detail response had no recognized sections", joberrors.CatAPI, false, nil)
	}
	if job.Title == "" {
		return nil, joberrors.New(joberrors.ResourceNotFound, "LinkedIn job detail was not found", joberrors.CatAPI, false, nil)
	}
	return &job, nil
}

type detailScanState struct {
	job            *domain.Job
	sawCard        bool
	sawDescription bool
}

func scanDetailValue(p *jsonParser, state *detailScanState) error {
	switch p.peek() {
	case '{':
		return p.consumeObject(func(key []byte) error {
			switch {
			case bytes.Equal(key, []byte("topCardV2")):
				if p.peek() == '{' {
					state.sawCard = true
					card, err := parseTopCardValue(p)
					if err != nil {
						return err
					}
					applyTopCard(state.job, &card)
					return nil
				}
				return p.skipValue()
			case bytes.Equal(key, []byte("jobDescription")):
				if p.peek() == '{' {
					state.sawDescription = true
					description, err := parseDescriptionValue(p)
					if err != nil {
						return err
					}
					state.job.Description = first(state.job.Description, description)
					return nil
				}
				return p.skipValue()
			default:
				return scanDetailValue(p, state)
			}
		})
	case '[':
		return p.consumeArray(func() error {
			return scanDetailValue(p, state)
		})
	case '"':
		_, err := p.parseString()
		return err
	default:
		return p.skipValue()
	}
}

type topCardData struct {
	postingTitle string
	nestedTitle  string
	employer     string
	tertiary     string
	hasNested    bool
	nested       *topCardData
}

func parseTopCardValue(p *jsonParser) (topCardData, error) {
	var card topCardData
	err := p.consumeObject(func(key []byte) error {
		switch {
		case bytes.Equal(key, []byte("jobPostingCard")) && p.peek() == '{':
			nested, err := parseTopCardValue(p)
			if err != nil {
				return err
			}
			card.nested, card.hasNested = &nested, true
			return nil
		case bytes.Equal(key, []byte("jobPostingTitle")):
			value, err := p.parseNullableString()
			card.postingTitle = first(card.postingTitle, value)
			return err
		case bytes.Equal(key, []byte("jobPosting")):
			if p.peek() != '{' {
				return p.skipValue()
			}
			return p.consumeObject(func(nestedKey []byte) error {
				if bytes.Equal(nestedKey, []byte("title")) {
					value, err := p.parseNullableString()
					card.nestedTitle = first(card.nestedTitle, value)
					return err
				}
				return p.skipValue()
			})
		case bytes.Equal(key, []byte("primaryDescription")):
			value, err := p.parseTextObject()
			card.employer = first(card.employer, value)
			return err
		case bytes.Equal(key, []byte("tertiaryDescription")):
			value, err := p.parseTextObject()
			card.tertiary = first(card.tertiary, value)
			return err
		default:
			return p.skipValue()
		}
	})
	return card, err
}

func applyTopCard(job *domain.Job, card *topCardData) {
	if card.hasNested {
		card = card.nested
	}
	job.Title = first(job.Title, card.postingTitle, card.nestedTitle)
	job.Employer = first(job.Employer, card.employer)
	if job.Location == "" && card.tertiary != "" {
		job.Location = strings.TrimSpace(strings.Split(card.tertiary, " · ")[0])
	}
}

func parseDescriptionValue(p *jsonParser) (string, error) {
	var postingDescription, directDescription string
	err := p.consumeObject(func(key []byte) error {
		switch {
		case bytes.Equal(key, []byte("jobPosting")) && p.peek() == '{':
			return p.consumeObject(func(nestedKey []byte) error {
				if bytes.Equal(nestedKey, []byte("description")) && p.peek() == '{' {
					value, err := p.parseTextObject()
					postingDescription = first(postingDescription, value)
					return err
				}
				return p.skipValue()
			})
		case bytes.Equal(key, []byte("description")) && p.peek() == '{':
			value, err := p.parseTextObject()
			directDescription = first(directDescription, value)
			return err
		default:
			return p.skipValue()
		}
	})
	return first(postingDescription, directDescription), err
}

func parseEasyApply(raw []byte) (*EasyApply, error) {
	result := &EasyApply{}
	parser := &jsonParser{raw: raw}
	state := &easyApplyScanState{result: result}
	if err := scanEasyApplyValue(parser, state); err != nil || !parser.atEnd() {
		return nil, joberrors.New(joberrors.APISchemaChanged, "invalid LinkedIn Easy Apply response", joberrors.CatAPI, false, errInvalidJSON)
	}
	if !state.recognized {
		return nil, joberrors.New(joberrors.APISchemaChanged, "LinkedIn Easy Apply response had no recognized application shape", joberrors.CatAPI, false, nil)
	}
	return result, nil
}

type easyApplyScanState struct {
	result     *EasyApply
	recognized bool
}

func scanEasyApplyValue(p *jsonParser, state *easyApplyScanState) error {
	switch p.peek() {
	case '{':
		return p.consumeObject(func(key []byte) error {
			switch {
			case bytes.Equal(key, []byte("onsiteApply")):
				p.space()
				if p.pos < len(p.raw) && p.raw[p.pos] == 't' {
					state.recognized = true
					state.result.Available = true
				} else if p.pos < len(p.raw) && p.raw[p.pos] == 'f' {
					state.recognized = true
				}
				return p.skipValue()
			case bytes.Equal(key, []byte("applyCtaText")):
				if p.peek() == '{' {
					text, err := p.parseTextObject()
					if err != nil {
						return err
					}
					if text != "" {
						state.recognized = true
						state.result.Available = true
					}
					return nil
				}
				return p.skipValue()
			case bytes.Equal(key, []byte("resume")):
				if p.peek() == '{' {
					name, err := parseNamedObject(p, "name")
					if err != nil {
						return err
					}
					if name != "" {
						state.recognized = true
						state.result.AcceptsResume = true
					}
					return nil
				}
				return p.skipValue()
			default:
				return scanEasyApplyValue(p, state)
			}
		})
	case '[':
		return p.consumeArray(func() error {
			return scanEasyApplyValue(p, state)
		})
	case '"':
		_, err := p.parseString()
		return err
	default:
		return p.skipValue()
	}
}

func parseNamedObject(p *jsonParser, field string) (string, error) {
	var result string
	err := p.consumeObject(func(key []byte) error {
		if bytes.Equal(key, []byte(field)) {
			value, err := p.parseNullableString()
			result = value
			return err
		}
		return p.skipValue()
	})
	return result, err
}
