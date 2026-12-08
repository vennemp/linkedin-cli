package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageArticleKeepsImagesBetweenText(t *testing.T) {
	dir := t.TempDir()
	imagePath := filepath.Join(dir, "diagram one.png")
	if err := os.WriteFile(imagePath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	source := []byte("# Test article\n\nBefore **image**.\n\n![Diagram](diagram%20one.png)\n\n## After image\n\nNext section.")
	draft, err := parseArticle(source, dir)
	if err != nil {
		t.Fatal(err)
	}
	type clipboardEntry struct {
		plain string
		html  string
	}
	var clipboard []clipboardEntry
	err = stageArticle(draft, strings.NewReader("\n\n\n\n"), io.Discard, func(plain, html string) error {
		clipboard = append(clipboard, clipboardEntry{plain, html})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(clipboard) != 4 ||
		clipboard[0] != (clipboardEntry{plain: "Test article"}) ||
		!strings.Contains(clipboard[1].html, "Before <strong>image</strong>.") ||
		strings.Contains(clipboard[1].html, "After image") ||
		clipboard[2] != (clipboardEntry{plain: imagePath}) ||
		!strings.Contains(clipboard[3].html, "<h2>After image</h2>") {
		t.Fatalf("unexpected clipboard sequence: %+v", clipboard)
	}
}

func TestArticleRejectsUnsupportedImagePlacements(t *testing.T) {
	for _, input := range []string{
		"# Title\n\nText ![Diagram](diagram.png) in the same paragraph.",
		"# Title\n\n![Diagram](https://example.com/figure.png)",
		"# Title\n\n![Diagram](missing.png)",
	} {
		if _, err := parseArticle([]byte(input), t.TempDir()); err == nil {
			t.Errorf("expected invalid image to fail validation for %q", input)
		}
	}
}
