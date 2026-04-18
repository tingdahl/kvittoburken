package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/ioutil"
	"log"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	sourceDir := "client"
	publicDir := "client/public"
	
	// Read source HTML files from sourceDir
	sourceFiles, err := ioutil.ReadDir(sourceDir)
	if err != nil {
		log.Fatalf("Failed to read source dir: %v", err)
	}

	// Regex to find internal JS and CSS references
	re := regexp.MustCompile(`(src|href)="(\/[^"]+\.(js|css))"`)

	for _, f := range sourceFiles {
		if filepath.Ext(f.Name()) != ".html" {
			continue
		}

		sourcePath := filepath.Join(sourceDir, f.Name())
		content, err := ioutil.ReadFile(sourcePath)
		if err != nil {
			log.Fatalf("Failed to read source HTML %s: %v", f.Name(), err)
		}

		// Replace references with SRI ones
		newContent := re.ReplaceAllStringFunc(string(content), func(match string) string {
			parts := re.FindStringSubmatch(match)
			attr := parts[1]
			url := parts[2]
			
			// Remove leading slash for local file lookup
			localPath := filepath.Join(publicDir, strings.TrimPrefix(url, "/"))
			
			// Calculate SHA256 hash of the asset
			data, err := ioutil.ReadFile(localPath)
			if err != nil {
				fmt.Printf("Warning: asset %s not found in %s, skipping integrity\n", url, publicDir)
				return match
			}
			
			sum := sha256.Sum256(data)
			hash := base64.StdEncoding.EncodeToString(sum[:])
			
			return fmt.Sprintf(`%s="%s" integrity="sha256-%s"`, attr, url, hash)
		})

		// Write to publicDir
		destPath := filepath.Join(publicDir, f.Name())
		err = ioutil.WriteFile(destPath, []byte(newContent), 0644)
		if err != nil {
			log.Fatalf("Failed to write versioned HTML %s: %v", f.Name(), err)
		}
		fmt.Printf("Generated SRI for %s -> %s\n", sourcePath, destPath)
	}
}
