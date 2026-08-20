package tests

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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

	// Read all TS files in client/src/ recursively
	var files []string
	err = filepath.Walk("../../client/src", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && strings.HasSuffix(path, ".ts") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Failed to walk client/src: %v", err)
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
