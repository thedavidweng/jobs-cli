package resumejson

import (
	"strings"
	"testing"
)

const validResume = `{
  "basics": {
    "name": "Ada Lovelace",
    "email": "ada@example.com",
    "phone": "+1 555 0100",
    "url": "https://example.com",
    "location": {
      "address": "1 Example Way",
      "postalCode": "12345",
      "city": "Vancouver",
      "countryCode": "CA",
      "region": "BC"
    },
    "profiles": [{"network": "LinkedIn", "url": "https://linkedin.com/in/ada"}]
  },
  "work": [{"name": "Analytical Engines Inc", "position": "Programmer"}],
  "education": [],
  "skills": [],
  "languages": [],
  "certificates": []
}`

func TestParseValidResume(t *testing.T) {
	candidate, err := Parse([]byte(validResume))
	if err != nil {
		t.Fatal(err)
	}
	if candidate.FullName != "Ada Lovelace" || candidate.Email != "ada@example.com" || candidate.LinkedIn != "https://linkedin.com/in/ada" {
		t.Fatalf("candidate = %#v", candidate)
	}
	if candidate.Location != "Vancouver" || candidate.Address["country"] != "CA" || len(candidate.Work) != 1 {
		t.Fatalf("candidate = %#v", candidate)
	}
}

func TestParseRejectsMalformedAndInvalidJSON(t *testing.T) {
	for _, input := range []string{`{"basics":`, `{"basics":{"email":"not-an-email"}}`} {
		if _, err := Parse([]byte(input)); err == nil || !strings.Contains(err.Error(), "JSON Resume v1.0.0: ") {
			t.Fatalf("Parse(%q) error = %v", input, err)
		}
	}
}

func BenchmarkParse(b *testing.B) {
	data := []byte(validResume)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Parse(data); err != nil {
			b.Fatal(err)
		}
	}
}
