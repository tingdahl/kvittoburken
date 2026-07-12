package tests

import (
	"io/ioutil"
	"path/filepath"
	"regexp"
	"testing"
)

func TestDOMReferences(t *testing.T) {
	// Read index.html from client directory (relative to project root)
	htmlContent, err := ioutil.ReadFile("../../client/index.html")
	if err != nil {
		t.Fatalf("Failed to read index.html: %v", err)
	}

	htmlStr := string(htmlContent)

	// Extract all id="..." attributes from HTML
	idRegex := regexp.MustCompile(`id=["']([^"']+)["']`)
	matches := idRegex.FindAllStringSubmatch(htmlStr, -1)

	validIDs := make(map[string]bool)
	for _, match := range matches {
		if len(match) > 1 {
			validIDs[match[1]] = true
		}
	}

	// Read all TS files in client/src/
	files, err := filepath.Glob("../../client/src/*.ts")
	if err != nil {
		t.Fatalf("Failed to glob client/src/*.ts: %v", err)
	}

	// Regex for document.getElementById('...') or getElementById("...")
	getByIdRegex := regexp.MustCompile(`getElementById\(['"]([^'"]+)['"]\)`)

	for _, file := range files {
		content, err := ioutil.ReadFile(file)
		if err != nil {
			t.Fatalf("Failed to read %s: %v", file, err)
		}

		calls := getByIdRegex.FindAllStringSubmatch(string(content), -1)
		for _, call := range calls {
			if len(call) > 1 {
				id := call[1]
				if !validIDs[id] {
					t.Errorf("DOM mismatch in %s: ID '%s' is referenced via getElementById but does not exist in index.html", file, id)
				}
			}
		}
	}
}
