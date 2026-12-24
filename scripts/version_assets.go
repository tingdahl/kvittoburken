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
	assetsBaseUrl := strings.TrimRight(os.Getenv("ASSETS_URL"), "/")
	if assetsBaseUrl == "" {
		assetsBaseUrl = strings.TrimRight(os.Getenv("ASSETS_BASE_URL"), "/")
	}
	if err := versionAssets(repoRoot, assetsBaseUrl); err != nil {
		log.Fatalf("%v", err)
	}
}

func versionAssets(repoRoot string, assetsBaseUrl string) error {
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

	// 1. Identify all JS/CSS/SVG/JSON assets in publicDir recursively and read contents into memory
	type AssetInfo struct {
		RelPath      string
		OriginalName string
		Ext          string
		NameNoExt    string
		HashedName   string
		OriginalPath string
		HashedPath   string
		RelDir       string
		SRI          string
		IsMapFile    bool
		IsBinary     bool
		Content      string
		SelfHash     [sha256.Size]byte
		NonMapRe     *regexp.Regexp
		MapTargetRe  *regexp.Regexp
		MapFileRe    *regexp.Regexp
	}

	assetMap := make(map[string]*AssetInfo)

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
			return fmt.Errorf("failed to read asset %s: %w", path, err)
		}

		isMapFile := strings.HasSuffix(info.Name(), ".js.map")
		isBinary := strings.HasSuffix(info.Name(), ".png") || strings.HasSuffix(info.Name(), ".ico") || strings.HasSuffix(info.Name(), ".jpg") || strings.HasSuffix(info.Name(), ".webp")
		content := string(data)

		if isMapFile {
			// If map has no sources, populate a placeholder source to prevent DevTools "No sources are declared" warnings
			if strings.Contains(content, `"sources":[]`) || strings.Contains(content, `"sources": []`) {
				content = strings.Replace(content, `"sources":[]`, `"sources":["<runtime>"]`, 1)
				content = strings.Replace(content, `"sources": []`, `"sources": ["<runtime>"]`, 1)
				content = strings.Replace(content, `"sourcesContent":[]`, `"sourcesContent":["// runtime helpers"]`, 1)
				content = strings.Replace(content, `"sourcesContent": []`, `"sourcesContent": ["// runtime helpers"]`, 1)
			}
		}

		nameWithoutExt := strings.TrimSuffix(info.Name(), ext)
		if isMapFile {
			nameWithoutExt = strings.TrimSuffix(info.Name(), ".js.map")
			ext = ".js.map"
		}

		quoted := regexp.QuoteMeta(info.Name())
		ai := &AssetInfo{
			RelPath:      relPath,
			OriginalName: info.Name(),
			Ext:          ext,
			NameNoExt:    nameWithoutExt,
			OriginalPath: path,
			RelDir:       relDir,
			IsMapFile:    isMapFile,
			IsBinary:     isBinary,
			Content:      content,
			SelfHash:     sha256.Sum256([]byte(content)),
		}
		if !strings.HasSuffix(info.Name(), ".map") {
			ai.NonMapRe = regexp.MustCompile("([/'\"=\\(\\s`])" + quoted + "(['\"`\\)\\s\\?#;,]|$)")
			ai.MapFileRe = regexp.MustCompile(`("file"\s*:\s*")` + quoted + `(")`)
		} else {
			ai.MapTargetRe = regexp.MustCompile(`(sourceMappingURL=(?:https?://[^\s/]+)?(?:/)?)(?:` + quoted + `)(\s|$)`)
		}

		assetMap[relPath] = ai
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to walk public dir: %w", err)
	}

	// Build deterministic targetList sorted by descending length so longer filenames
	// (e.g. manual_workflow.js) are matched before shorter substrings (e.g. workflow.js).
	targetList := make([]*AssetInfo, 0, len(assetMap))
	for _, info := range assetMap {
		targetList = append(targetList, info)
	}
	sort.Slice(targetList, func(i, j int) bool {
		if len(targetList[i].OriginalName) != len(targetList[j].OriginalName) {
			return len(targetList[i].OriginalName) > len(targetList[j].OriginalName)
		}
		return targetList[i].RelPath < targetList[j].RelPath
	})

	// 2a. Build direct dependency graph using the same regexes as the rewrite pass
	deps := make(map[string][]string, len(assetMap))
	for _, info := range targetList {
		if info.IsBinary {
			continue
		}
		for _, targetInfo := range targetList {
			if targetInfo.RelPath == info.RelPath {
				continue
			}
			var re *regexp.Regexp
			if !info.IsMapFile {
				if !strings.HasSuffix(targetInfo.OriginalName, ".map") {
					re = targetInfo.NonMapRe
				} else {
					re = targetInfo.MapTargetRe
				}
			} else if !strings.HasSuffix(targetInfo.OriginalName, ".map") {
				re = targetInfo.MapFileRe
			}
			if re != nil && re.MatchString(info.Content) {
				deps[info.RelPath] = append(deps[info.RelPath], targetInfo.RelPath)
			}
		}
	}

	// 2b. Compute transitive content hash over each asset's reachable closure (cycle-safe)
	for _, info := range targetList {
		visited := map[string]bool{info.RelPath: true}
		queue := []string{info.RelPath}
		for len(queue) > 0 {
			curr := queue[0]
			queue = queue[1:]
			for _, dep := range deps[curr] {
				if !visited[dep] {
					visited[dep] = true
					queue = append(queue, dep)
				}
			}
		}

		var hashHex string
		if len(visited) == 1 {
			hashHex = fmt.Sprintf("%x", info.SelfHash[:12])
		} else {
			closure := make([]string, 0, len(visited))
			for rel := range visited {
				closure = append(closure, rel)
			}
			sort.Strings(closure)

			h := sha256.New()
			h.Write([]byte("self:" + info.RelPath + "\x00"))
			h.Write(info.SelfHash[:])
			for _, rel := range closure {
				h.Write([]byte("dep:" + rel + "\x00"))
				depInfo := assetMap[rel]
				h.Write(depInfo.SelfHash[:])
			}
			var sum [sha256.Size]byte
			h.Sum(sum[:0])
			hashHex = fmt.Sprintf("%x", sum[:12])
		}

		info.HashedName = fmt.Sprintf("%s-%s%s", info.NameNoExt, hashHex, info.Ext)
		info.HashedPath = filepath.Join(publicDir, info.RelDir, info.HashedName)
	}

	// 2c. Single rewrite pass using final transitive hashed names, then write & compute SRI
	for _, info := range targetList {
		content := info.Content
		if !info.IsBinary {
			for _, targetInfo := range targetList {
				if !info.IsMapFile {
					if !strings.HasSuffix(targetInfo.OriginalName, ".map") {
						content = targetInfo.NonMapRe.ReplaceAllString(content, `${1}`+targetInfo.HashedName+`${2}`)
					} else {
						content = targetInfo.MapTargetRe.ReplaceAllString(content, `${1}`+targetInfo.HashedName+`${2}`)
					}
				} else if !strings.HasSuffix(targetInfo.OriginalName, ".map") {
					content = targetInfo.MapFileRe.ReplaceAllString(content, `${1}`+targetInfo.HashedName+`${2}`)
				}
			}
		}

		finalData := []byte(content)
		if err := ioutil.WriteFile(info.HashedPath, finalData, 0644); err != nil {
			return fmt.Errorf("failed to write hashed asset %s: %w", info.HashedName, err)
		}

		sum := sha256.Sum256(finalData)
		info.SRI = base64.StdEncoding.EncodeToString(sum[:])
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
		return fmt.Errorf("failed to read source dir: %w", err)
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
			return fmt.Errorf("failed to read source HTML %s: %w", f.Name(), err)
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
				matchedInfo = info
			} else {
				for _, info := range assetMap {
					if filepath.Base(cleanUrl) == info.OriginalName {
						matchedInfo = info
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
			return fmt.Errorf("failed to write versioned HTML %s: %w", f.Name(), err)
		}
		fmt.Printf("Generated versioned HTML for %s -> %s\n", sourcePath, destPath)
	}

	// 6. Pre-compress all assets in publicDir with Zstd (best compression)
	log.Printf("Pre-compressing all static assets in %s with Zstd...", publicDir)
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
	if err != nil {
		return fmt.Errorf("failed to initialize Zstd encoder: %w", err)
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
		return fmt.Errorf("failed to pre-compress static assets: %w", err)
	}
	log.Printf("Successfully pre-compressed %d static assets with Zstd.", compressedCount)
	return nil
}
