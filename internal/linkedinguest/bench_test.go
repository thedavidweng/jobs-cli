package linkedinguest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/thedavidweng/jobs-cli/v2/internal/htmlscan"
)

func BenchmarkParseSearchPage(b *testing.B) {
	data, err := os.ReadFile(filepath.Join("testdata", "search_page_1.html"))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc, err := htmlscan.Parse(data)
		if err != nil {
			b.Fatal(err)
		}
		for _, card := range parseCards(doc) {
			if _, aerr := jobFromCard(card); aerr != nil {
				b.Fatal(aerr)
			}
		}
	}
}
