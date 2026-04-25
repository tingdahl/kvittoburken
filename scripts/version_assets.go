package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/ioutil"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	sourceDir := "client"
	publicDir := "client/public"

	// 0. Cleanup: remove ONLY existing hashed files to avoid accumulation
	// Hashed files follow the pattern: name-hash.ext or name.hash.ext
	existingFiles, _ := ioutil.ReadDir(publicDir)
	hashedRegex := regexp.MustCompile(`[-.][0-9a-f]{24}\.(js|css|js\.map)$`)
	for _, f := range existingFiles {
		if hashedRegex.MatchString(f.Name()) {
			os.Remove(filepath.Join(publicDir, f.Name()))
		}
	}

	// 1. Identify all JS/CSS assets in publicDir and compute hashes
	assets, err := ioutil.ReadDir(publicDir)
	if err != nil {
		log.Fatalf("Failed to read public dir: %v", err)
	}

	type AssetInfo struct {
		OriginalName string
		HashedName   string
		OriginalPath string
		HashedPath   string
		SRI          string
	}

	assetMap := make(map[string]AssetInfo)

	for _, f := range assets {
		ext := filepath.Ext(f.Name())
		if ext != ".js" && ext != ".css" && !strings.HasSuffix(f.Name(), ".js.map") {
			continue
		}
		// Skip if it's already a hashed file (though we cleaned them up, safety first)
		if hashedRegex.MatchString(f.Name()) {
			continue
		}

		originalPath := filepath.Join(publicDir, f.Name())
		data, err := ioutil.ReadFile(originalPath)
		if err != nil {
			log.Fatalf("Failed to read asset %s: %v", f.Name(), err)
		}

		sum := sha256.Sum256(data)
		hashHex := fmt.Sprintf("%x", sum[:12]) // 12-char hex hash (24 chars)
		
		nameWithoutExt := strings.TrimSuffix(f.Name(), ext)
		if strings.HasSuffix(f.Name(), ".js.map") {
			nameWithoutExt = strings.TrimSuffix(f.Name(), ".js.map")
			ext = ".js.map"
		}
		
		hashedName := fmt.Sprintf("%s-%s%s", nameWithoutExt, hashHex, ext)

		assetMap[f.Name()] = AssetInfo{
			OriginalName: f.Name(),
			HashedName:   hashedName,
			OriginalPath: originalPath,
			HashedPath:   filepath.Join(publicDir, hashedName),
		}
	}

	// 2. Process JS/CSS files to update internal references
	for _, info := range assetMap {
		data, err := ioutil.ReadFile(info.OriginalPath)
		if err != nil {
			log.Fatalf("Failed to read %s: %v", info.OriginalName, err)
		}

		content := string(data)
		isMapFile := strings.HasSuffix(info.OriginalName, ".js.map")

		for original, target := range assetMap {
			if !isMapFile {
				if !strings.HasSuffix(original, ".map") {
					// Replace "./file.js" or "/file.js" or "file.js" in imports
					content = strings.ReplaceAll(content, "./"+original, "./"+target.HashedName)
					content = strings.ReplaceAll(content, "/"+original, "/"+target.HashedName)
				} else {
					// Replace sourceMappingURL=file.js.map
					content = strings.ReplaceAll(content, "sourceMappingURL="+original, "sourceMappingURL="+target.HashedName)
				}
			}
			// Replace "file":"filename" in map files safely
			if isMapFile {
				if !strings.HasSuffix(original, ".map") {
					content = strings.ReplaceAll(content, "\"file\":\""+original+"\"", "\"file\":\""+target.HashedName+"\"")
				}
			}
		}

		// Write the versioned file
		err = ioutil.WriteFile(info.HashedPath, []byte(content), 0644)
		if err != nil {
			log.Fatalf("Failed to write hashed asset %s: %v", info.HashedName, err)
		}

		// Update SRI with the final content (including hashed imports)
		finalData := []byte(content)
		sum := sha256.Sum256(finalData)
		sri := base64.StdEncoding.EncodeToString(sum[:])
		
		// Update map with final SRI
		updatedInfo := assetMap[info.OriginalName]
		updatedInfo.SRI = sri
		assetMap[info.OriginalName] = updatedInfo
	}

	// 3. Process HTML files (and remove unhashed originals to avoid duplicate maps confusing the debugger)
	for _, info := range assetMap {
		if strings.HasSuffix(info.OriginalName, ".js") || strings.HasSuffix(info.OriginalName, ".js.map") {
			os.Remove(info.OriginalPath)
		}
	}

	sourceFiles, err := ioutil.ReadDir(sourceDir)
	if err != nil {
		log.Fatalf("Failed to read source dir: %v", err)
	}

	// Regex to find internal JS and CSS references in HTML with attributes (for SRI)
	reAttr := regexp.MustCompile(`(src|href)="(\/[^"]+\.(js|css))"`)
	// Regex for other quoted internal URLs (e.g. in importmap)
	reQuote := regexp.MustCompile(`"(\/[^"]+\.(js|css))"`)

	for _, f := range sourceFiles {
		if filepath.Ext(f.Name()) != ".html" {
			continue
		}

		sourcePath := filepath.Join(sourceDir, f.Name())
		content, err := ioutil.ReadFile(sourcePath)
		if err != nil {
			log.Fatalf("Failed to read source HTML %s: %v", f.Name(), err)
		}

		// First pass: replace src/href with SRI
		newContent := reAttr.ReplaceAllStringFunc(string(content), func(match string) string {
			parts := reAttr.FindStringSubmatch(match)
			attr := parts[1]
			url := parts[2]
			
			basename := filepath.Base(url)
			if info, ok := assetMap[basename]; ok {
				newUrl := strings.Replace(url, basename, info.HashedName, 1)
				return fmt.Sprintf(`%s="%s" integrity="sha256-%s"`, attr, newUrl, info.SRI)
			}
			
			return match
		})

		// Second pass: replace other quoted URLs (like in importmap)
		newContent = reQuote.ReplaceAllStringFunc(newContent, func(match string) string {
			parts := reQuote.FindStringSubmatch(match)
			url := parts[1]

			// Avoid double-replacing if it was already handled by reAttr
			if strings.Contains(match, "integrity=") {
				return match
			}

			basename := filepath.Base(url)
			if info, ok := assetMap[basename]; ok {
				newUrl := strings.Replace(url, basename, info.HashedName, 1)
				return fmt.Sprintf(`"%s"`, newUrl)
			}

			return match
		})

		destPath := filepath.Join(publicDir, f.Name())
		err = ioutil.WriteFile(destPath, []byte(newContent), 0644)
		if err != nil {
			log.Fatalf("Failed to write versioned HTML %s: %v", f.Name(), err)
		}
		fmt.Printf("Generated versioned HTML for %s -> %s\n", sourcePath, destPath)
	}
}
