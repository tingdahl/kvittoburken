package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/klauspost/compress/zstd"
)


func resolveRepoRoot() string {
	if _, err := os.Stat("client"); err == nil {
		return "."
	}
	if _, err := os.Stat(filepath.Join("..", "client")); err == nil {
		return ".."
	}
	return "."
}

func main() {
	repoRoot := resolveRepoRoot()
	sourceDir := filepath.Join(repoRoot, "client")
	publicDir := filepath.Join(repoRoot, "client", "public")
	importMapPath := filepath.Join(sourceDir, "importmap.json")

	// 0. Cleanup: remove existing hashed and .zst/.br files to avoid accumulation
	hashedRegex := regexp.MustCompile(`[-.][0-9a-f]{24}\.(js|mjs|css|svg|json|js\.map|mjs\.map)(\.br|\.zst)?$`)
	err := filepath.Walk(publicDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() && (hashedRegex.MatchString(info.Name()) || strings.HasSuffix(info.Name(), ".br") || strings.HasSuffix(info.Name(), ".zst")) {
			os.Remove(path)
		}
		return nil
	})
	if err != nil {
		log.Printf("Warning during hashed cleanup: %v", err)
	}

	// 1. Identify all JS/CSS/SVG/JSON assets in publicDir recursively and compute hashes
	type AssetInfo struct {
		OriginalName string
		HashedName   string
		OriginalPath string
		HashedPath   string
		RelDir       string
		SRI          string
	}

	assetMap := make(map[string]AssetInfo)

	err = filepath.Walk(publicDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}

		ext := filepath.Ext(info.Name())
		if ext != ".js" && ext != ".mjs" && ext != ".css" && ext != ".svg" && ext != ".json" && !strings.HasSuffix(info.Name(), ".js.map") && !strings.HasSuffix(info.Name(), ".mjs.map") {
			return nil
		}
		if hashedRegex.MatchString(info.Name()) {
			return nil
		}

		relPath, _ := filepath.Rel(publicDir, path)
		relDir := filepath.Dir(relPath)

		data, err := ioutil.ReadFile(path)
		if err != nil {
			log.Fatalf("Failed to read asset %s: %v", path, err)
		}

		sum := sha256.Sum256(data)
		hashHex := fmt.Sprintf("%x", sum[:12]) // 12-byte hex hash (24 chars)

		nameWithoutExt := strings.TrimSuffix(info.Name(), ext)
		if strings.HasSuffix(info.Name(), ".js.map") {
			nameWithoutExt = strings.TrimSuffix(info.Name(), ".js.map")
			ext = ".js.map"
		}

		hashedName := fmt.Sprintf("%s-%s%s", nameWithoutExt, hashHex, ext)
		hashedPath := filepath.Join(publicDir, relDir, hashedName)

		assetMap[relPath] = AssetInfo{
			OriginalName: info.Name(),
			HashedName:   hashedName,
			OriginalPath: path,
			HashedPath:   hashedPath,
			RelDir:       relDir,
		}
		return nil
	})
	if err != nil {
		log.Fatalf("Failed to walk public dir: %v", err)
	}

	// 2. Process JS/CSS/JSON files to update internal references
	var targetList []AssetInfo
	for _, targetInfo := range assetMap {
		targetList = append(targetList, targetInfo)
	}

	// Sort targets by descending length so longer filenames (e.g. manual_workflow.js)
	// are matched before shorter substrings (e.g. workflow.js).
	sort.Slice(targetList, func(i, j int) bool {
		return len(targetList[i].OriginalName) > len(targetList[j].OriginalName)
	})

	for relPath, info := range assetMap {
		data, err := ioutil.ReadFile(info.OriginalPath)
		if err != nil {
			log.Fatalf("Failed to read %s: %v", info.OriginalPath, err)
		}

		content := string(data)
		isMapFile := strings.HasSuffix(info.OriginalName, ".js.map")
		isBinary := strings.HasSuffix(info.OriginalName, ".png") || strings.HasSuffix(info.OriginalName, ".ico") || strings.HasSuffix(info.OriginalName, ".jpg") || strings.HasSuffix(info.OriginalName, ".webp")

		if isMapFile {
			// If map has no sources, populate a placeholder source to prevent DevTools "No sources are declared" warnings
			if strings.Contains(content, `"sources":[]`) || strings.Contains(content, `"sources": []`) {
				content = strings.Replace(content, `"sources":[]`, `"sources":["<runtime>"]`, 1)
				content = strings.Replace(content, `"sources": []`, `"sources": ["<runtime>"]`, 1)
				content = strings.Replace(content, `"sourcesContent":[]`, `"sourcesContent":["// runtime helpers"]`, 1)
				content = strings.Replace(content, `"sourcesContent": []`, `"sourcesContent": ["// runtime helpers"]`, 1)
			}
		}

		if !isBinary {
			for _, targetInfo := range targetList {
				if !isMapFile {
					if !strings.HasSuffix(targetInfo.OriginalName, ".map") {
						// Boundary-aware filename replacement (preceded by / ' " ` = ( or whitespace, followed by ' " ` ) whitespace ? # ; , or end of line)
						re := regexp.MustCompile("([/'\"=\\(\\s`])" + regexp.QuoteMeta(targetInfo.OriginalName) + "(['\"`\\)\\s\\?#;,]|$)")
						content = re.ReplaceAllString(content, `${1}`+targetInfo.HashedName+`${2}`)
					} else {
						reSourceMap := regexp.MustCompile(`(sourceMappingURL=(?:https?://[^\s/]+)?(?:/)?)(?:` + regexp.QuoteMeta(targetInfo.OriginalName) + `)(\s|$)`)
						content = reSourceMap.ReplaceAllString(content, `${1}`+targetInfo.HashedName+`${2}`)
					}
				} else {
					if !strings.HasSuffix(targetInfo.OriginalName, ".map") {
						reMap := regexp.MustCompile(`("file"\s*:\s*")` + regexp.QuoteMeta(targetInfo.OriginalName) + `(")`)
						content = reMap.ReplaceAllString(content, `${1}`+targetInfo.HashedName+`${2}`)
					}
				}
			}
		}

		// Write the versioned file
		err = ioutil.WriteFile(info.HashedPath, []byte(content), 0644)
		if err != nil {
			log.Fatalf("Failed to write hashed asset %s: %v", info.HashedName, err)
		}

		// Update SRI with final content
		finalData := []byte(content)
		sum := sha256.Sum256(finalData)
		sri := base64.StdEncoding.EncodeToString(sum[:])

		info.SRI = sri
		assetMap[relPath] = info
	}

	// 3. Remove unhashed original assets (JS, MJS, CSS, SVG, JSON, map files)
	for _, info := range assetMap {
		os.Remove(info.OriginalPath)
	}

	// Remove any leftover typescript definition files in publicDir
	_ = filepath.Walk(publicDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(info.Name(), ".d.ts") {
			os.Remove(path)
		}
		return nil
	})

	assetsBaseUrl := strings.TrimRight(os.Getenv("ASSETS_URL"), "/")
	if assetsBaseUrl == "" {
		assetsBaseUrl = strings.TrimRight(os.Getenv("ASSETS_BASE_URL"), "/")
	}
	if assetsBaseUrl != "" {
		log.Printf("Using assets base URL: %s", assetsBaseUrl)
	}

	// 4. Build versioned import map content and compute SRI for external CDN dependencies
	var versionedImportMapJSON string
	var modulePreloads []string

	if importMapBytes, err := ioutil.ReadFile(importMapPath); err == nil {
		var rawMap map[string]interface{}
		if err := json.Unmarshal(importMapBytes, &rawMap); err == nil {
			if imports, ok := rawMap["imports"].(map[string]interface{}); ok {
				for modName, target := range imports {
					targetStr, isStr := target.(string)
					if !isStr {
						continue
					}

					if strings.HasPrefix(targetStr, "/") {
						cleanUrl := strings.TrimPrefix(targetStr, "/")
						if info, ok := assetMap[cleanUrl]; ok {
							dir := filepath.Dir(cleanUrl)
							newUrl := "/" + info.HashedName
							if dir != "." {
								newUrl = "/" + filepath.Join(dir, info.HashedName)
							}
							imports[modName] = assetsBaseUrl + newUrl
						} else {
							for _, info := range assetMap {
								if filepath.Base(cleanUrl) == info.OriginalName {
									dir := filepath.Dir(cleanUrl)
									newUrl := "/" + info.HashedName
									if dir != "." {
										newUrl = "/" + filepath.Join(dir, info.HashedName)
									}
									imports[modName] = assetsBaseUrl + newUrl
									break
								}
							}
						}
					} else if strings.HasPrefix(targetStr, "https://") || strings.HasPrefix(targetStr, "http://") {
						// External CDN module: fetch and compute cryptographic SRI hash
						log.Printf("Fetching external CDN dependency %s (%s) for SRI computation...", modName, targetStr)
						resp, err := http.Get(targetStr)
						if err == nil && resp.StatusCode == 200 {
							body, err := ioutil.ReadAll(resp.Body)
							resp.Body.Close()
							if err == nil {
								sum := sha256.Sum256(body)
								sri := base64.StdEncoding.EncodeToString(sum[:])
								preloadTag := fmt.Sprintf(`    <link rel="modulepreload" href="%s" integrity="sha256-%s" crossorigin="anonymous">`, targetStr, sri)
								modulePreloads = append(modulePreloads, preloadTag)
								log.Printf("Calculated SRI for %s -> sha256-%s", targetStr, sri)
							}
						} else {
							log.Printf("Warning: Failed to fetch CDN dependency %s for SRI: %v", targetStr, err)
						}
					}
				}
			}
			prettyJSON, _ := json.MarshalIndent(rawMap, "      ", "  ")
			versionedImportMapJSON = fmt.Sprintf("    <script type=\"importmap\">\n      %s\n    </script>", string(prettyJSON))
			if len(modulePreloads) > 0 {
				versionedImportMapJSON += "\n" + strings.Join(modulePreloads, "\n")
			}
		}
	}

	// 5. Process HTML files in sourceDir
	sourceFiles, err := ioutil.ReadDir(sourceDir)
	if err != nil {
		log.Fatalf("Failed to read source dir: %v", err)
	}

	reAttr := regexp.MustCompile(`(src|href)="([^"]+\.(js|css|svg|png|ico|jpg|webp))"`)
	reImportMapTag := regexp.MustCompile(`(?s)<script\s+type="importmap".*?</script>`)

	for _, f := range sourceFiles {
		if filepath.Ext(f.Name()) != ".html" {
			continue
		}

		sourcePath := filepath.Join(sourceDir, f.Name())
		contentBytes, err := ioutil.ReadFile(sourcePath)
		if err != nil {
			log.Fatalf("Failed to read source HTML %s: %v", f.Name(), err)
		}

		content := string(contentBytes)

		// Inject versioned import map and SRI preloads
		if versionedImportMapJSON != "" {
			content = reImportMapTag.ReplaceAllString(content, versionedImportMapJSON)
		}

		// Replace src/href with SRI and assetsBaseUrl
		newContent := reAttr.ReplaceAllStringFunc(content, func(match string) string {
			parts := reAttr.FindStringSubmatch(match)
			attr := parts[1]
			url := parts[2]

			cleanUrl := strings.TrimPrefix(url, "/")
			var matchedInfo *AssetInfo
			if info, ok := assetMap[cleanUrl]; ok {
				matchedInfo = &info
			} else {
				for _, info := range assetMap {
					if filepath.Base(cleanUrl) == info.OriginalName {
						matchedInfo = &info
						break
					}
				}
			}

			if matchedInfo != nil {
				newUrl := "/" + matchedInfo.HashedName
				if matchedInfo.RelDir != "." && matchedInfo.RelDir != "" {
					newUrl = "/" + filepath.Join(matchedInfo.RelDir, matchedInfo.HashedName)
				}
				fullUrl := assetsBaseUrl + newUrl
				isScriptOrStyle := strings.HasSuffix(matchedInfo.HashedName, ".js") || strings.HasSuffix(matchedInfo.HashedName, ".css")
				if assetsBaseUrl != "" {
					if isScriptOrStyle && matchedInfo.SRI != "" {
						return fmt.Sprintf(`%s="%s" integrity="sha256-%s" crossorigin="anonymous"`, attr, fullUrl, matchedInfo.SRI)
					}
					return fmt.Sprintf(`%s="%s" crossorigin="anonymous"`, attr, fullUrl)
				}
				if isScriptOrStyle && matchedInfo.SRI != "" {
					return fmt.Sprintf(`%s="%s" integrity="sha256-%s"`, attr, fullUrl, matchedInfo.SRI)
				}
				return fmt.Sprintf(`%s="%s"`, attr, fullUrl)
			}

			// If assetsBaseUrl is set and it's an unhashed media file not in assetMap
			if assetsBaseUrl != "" && !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
				return fmt.Sprintf(`%s="%s/%s"`, attr, assetsBaseUrl, strings.TrimPrefix(url, "/"))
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

	// 6. Pre-compress all assets in publicDir with Zstd (best compression)
	log.Printf("Pre-compressing all static assets in %s with Zstd...", publicDir)
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
	if err != nil {
		log.Fatalf("Failed to initialize Zstd encoder: %v", err)
	}
	defer encoder.Close()

	compressedCount := 0
	err = filepath.Walk(publicDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		if strings.HasSuffix(path, ".zst") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("failed to read %s for compression: %w", path, err)
		}
		compressed := encoder.EncodeAll(data, nil)
		zstPath := path + ".zst"
		if err := os.WriteFile(zstPath, compressed, 0644); err != nil {
			return fmt.Errorf("failed to write %s: %w", zstPath, err)
		}
		// Remove uncompressed original asset to minimize disk usage and container size
		_ = os.Remove(path)
		compressedCount++
		return nil
	})
	if err != nil {
		log.Fatalf("Failed to pre-compress static assets: %v", err)
	}
	log.Printf("Successfully pre-compressed %d static assets with Zstd.", compressedCount)
}
