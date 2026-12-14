package output

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"testing"
	"time"

	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

func TestJSONReferenceExamples(t *testing.T) {
	doc, err := os.ReadFile("../../JSON_SCHEMA.md")
	if err != nil {
		t.Fatal(err)
	}
	const fence = "```"
	fences := regexp.MustCompile(`(?m)^` + fence + `json[ \t]*\r?\n((?:.*\n)*?)` + fence + `[ \t]*\r?$`)
	blocks := fences.FindAllSubmatchIndex(doc, -1)
	if len(blocks) == 0 {
		t.Fatal("no JSON examples found")
	}

	examples := map[string]any{}
	heading := regexp.MustCompile(`(?m)^## (.+?)\r?$`)
	for _, block := range blocks {
		var example any
		if err := json.Unmarshal(doc[block[2]:block[3]], &example); err != nil {
			t.Errorf("JSON_SCHEMA.md:%d: %v", bytes.Count(doc[:block[0]], []byte("\n"))+1, err)
			continue
		}
		sections := heading.FindAllSubmatch(doc[:block[0]], -1)
		if len(sections) > 0 {
			name := string(sections[len(sections)-1][1])
			if name == "Success Envelope" || name == "Error Envelope" {
				if _, exists := examples[name]; exists {
					t.Errorf("multiple JSON examples for %s", name)
				}
				examples[name] = example
			}
		}
	}

	tests := []struct {
		section string
		render  func(*Renderer)
	}{
		{"Success Envelope", func(r *Renderer) {
			r.RenderSuccess(NewEnvelope("search", "default", SchemaVersion, "3576b7e2-a95e-4f04-a5e0-e44fd21217f3", map[string]string{"example": "command result"}, 123*time.Millisecond))
		}},
		{"Error Envelope", func(r *Renderer) {
			err := joberrors.New(joberrors.InvalidArguments, "Missing search query", joberrors.CatValidation, false, nil)
			r.RenderError(NewErrorEnvelope("search", "default", SchemaVersion, "3576b7e2-a95e-4f04-a5e0-e44fd21217f3", err, 0))
		}},
	}
	for _, test := range tests {
		t.Run(test.section, func(t *testing.T) {
			want, found := examples[test.section]
			if !found {
				t.Fatal("missing JSON example")
			}
			var stdout, stderr bytes.Buffer
			test.render(NewRenderer(&stdout, &stderr, true, false))
			var got any
			if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("renderer output differs from documented example: %s", &stdout)
			}
			if stderr.Len() != 0 {
				t.Errorf("unexpected stderr: %s", &stderr)
			}
		})
	}
}
