package artifact_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/thedavidweng/jobs-cli/v2/internal/artifact"
)

func TestSHA256File(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.bin")
	payload := []byte("streamed payload")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := artifact.SHA256File(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	if want := hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("hash = %s, want %s", got, want)
	}
}

func TestSHA256FileMissing(t *testing.T) {
	if _, err := artifact.SHA256File(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected an error for a missing file")
	}
}

func TestFileHashMatches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.bin")
	payload := []byte("abc")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	matches, err := artifact.FileHashMatches(path, hex.EncodeToString(sum[:]))
	if err != nil || !matches {
		t.Fatalf("matches = %t err = %v", matches, err)
	}
	matches, err = artifact.FileHashMatches(path, hex.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	if matches {
		t.Fatal("mismatched hash reported as matching")
	}
}
