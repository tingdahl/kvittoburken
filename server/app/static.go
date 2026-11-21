//go:build !exclude_static && !no_static

package app

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"bokforing/common"

	"github.com/tingdahl/goutils/storage"
)

func init() {
	_ = mime.AddExtensionType(".js", common.ContentTypeApplicationJavascript)
	_ = mime.AddExtensionType(".mjs", common.ContentTypeApplicationJavascript)
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	_ = mime.AddExtensionType(".json", common.ContentTypeApplicationJson)
	_ = mime.AddExtensionType(".css", "text/css")
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
}

var (
	cspHeaderValue   string
	hashedAssetRegex = regexp.MustCompile(`[-.][0-9a-f]{24}\.(js|mjs|css|svg|json|js\.map|mjs\.map)$`)
)

func initStatic(srv *webServer, extraConnectSrc ...string) {
	publicDir := "./client/public"
	if _, err := os.Stat("/app/client/public"); err == nil {
		publicDir = "/app/client/public"
	}
	srv.publicDir = filepath.Clean(publicDir)
	initCSP(srv.publicDir, extraConnectSrc...)
}

func registerStaticRoutes(mainMux *http.ServeMux, srv *webServer) {
	mainMux.HandleFunc("/", srv.handleSPA)
}

func getCSPHeader(extraConnectSrc ...string) string {
	if cspHeaderValue != "" {
		return cspHeaderValue
	}
	return buildCSP(extraConnectSrc, "'self'", "'wasm-unsafe-eval'")
}

func (s *webServer) serveStaticAsset(w http.ResponseWriter, r *http.Request, filePath string) {
	acceptEncoding := r.Header.Get("Accept-Encoding")
	supportsZstd := strings.Contains(acceptEncoding, "zstd")

	zstPath := filePath + ".zst"
	hasZst := false
	if fi, err := os.Stat(zstPath); err == nil && !fi.IsDir() {
		hasZst = true
	}

	hasUncompressed := false
	if fi, err := os.Stat(filePath); err == nil && !fi.IsDir() {
		hasUncompressed = true
	}

	if !hasZst && !hasUncompressed {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Vary", "Accept-Encoding")

	base := filepath.Base(filePath)
	if hashedAssetRegex.MatchString(base) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if strings.HasSuffix(base, ".html") {
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}

	ext := filepath.Ext(filePath)
	ctype := mime.TypeByExtension(ext)
	if ctype == "" {
		switch ext {
		case ".js", ".mjs":
			ctype = common.ContentTypeApplicationJavascript
		case ".json":
			ctype = common.ContentTypeApplicationJson
		case ".css":
			ctype = "text/css"
		case ".html":
			ctype = "text/html; charset=utf-8"
		case ".svg":
			ctype = "image/svg+xml"
		case ".wasm":
			ctype = "application/wasm"
		case ".map":
			ctype = common.ContentTypeApplicationJson
		default:
			ctype = "application/octet-stream"
		}
	}
	w.Header().Set(common.ContentTypeString, ctype)

	if supportsZstd && hasZst {
		w.Header().Set("Content-Encoding", "zstd")
		http.ServeFile(w, r, zstPath)
		return
	}

	if hasUncompressed {
		http.ServeFile(w, r, filePath)
		return
	}

	if hasZst {
		compressedBytes, err := os.ReadFile(zstPath)
		if err == nil {
			decompressed, err := storage.DecompressZstd(compressedBytes)
			if err == nil {
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(decompressed)))
				w.Write(decompressed)
				return
			}
		}
	}

	http.NotFound(w, r)
}

func (s *webServer) handleSPA(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	if strings.Contains(path, "\x00") {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	cleanPath := filepath.Clean(path)
	fullPath := filepath.Join(s.publicDir, cleanPath)

	if !strings.HasPrefix(fullPath, s.publicDir) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	for _, segment := range strings.Split(cleanPath, "/") {
		if strings.HasPrefix(segment, ".") && segment != "." && segment != ".." {
			http.NotFound(w, r)
			return
		}
	}

	lower := strings.ToLower(cleanPath)
	blockedExts := []string{".ts", ".go", ".env", ".pb", ".git", ".bak", ".mod", ".sum", ".yaml", ".yml", ".toml", ".sh", ".sql"}
	for _, ext := range blockedExts {
		if strings.HasSuffix(lower, ext) {
			http.NotFound(w, r)
			return
		}
	}

	if path != "/" && !strings.Contains(path, ".") && !strings.HasPrefix(path, "/api/") {
		htmlPath := filepath.Join(s.publicDir, cleanPath+".html")
		if strings.HasPrefix(htmlPath, s.publicDir) {
			if fi, err := os.Stat(htmlPath); err == nil && !fi.IsDir() {
				s.serveStaticAsset(w, r, htmlPath)
				return
			}
			if fi, err := os.Stat(htmlPath + ".zst"); err == nil && !fi.IsDir() {
				s.serveStaticAsset(w, r, htmlPath)
				return
			}
		}
		s.serveStaticAsset(w, r, filepath.Join(s.publicDir, "index.html"))
		return
	}

	if path == "/" {
		s.serveStaticAsset(w, r, filepath.Join(s.publicDir, "index.html"))
		return
	}

	s.serveStaticAsset(w, r, fullPath)
}

func initCSP(publicDir string, extraConnectSrc ...string) {
	reScript := regexp.MustCompile(`(?s)<script(?:\s+[^>]*)?>(.*?)</script>`)
	hashes := make(map[string]bool)

	files, err := os.ReadDir(publicDir)
	if err == nil {
		for _, f := range files {
			name := f.Name()
			var content []byte
			var err error
			if strings.HasSuffix(name, ".html") {
				content, err = os.ReadFile(filepath.Join(publicDir, name))
			} else if strings.HasSuffix(name, ".html.zst") {
				raw, rErr := os.ReadFile(filepath.Join(publicDir, name))
				if rErr == nil {
					content, err = storage.DecompressZstd(raw)
				} else {
					err = rErr
				}
			} else {
				continue
			}

			if err == nil {
				matches := reScript.FindAllSubmatch(content, -1)
				for _, m := range matches {
					if len(m) > 1 {
						scriptContent := string(m[1])
						if strings.TrimSpace(scriptContent) != "" {
							sum := sha256.Sum256([]byte(scriptContent))
							b64 := base64.StdEncoding.EncodeToString(sum[:])
							hashes[b64] = true
						}
					}
				}
			}
		}
	}

	var scriptSrcParts []string
	scriptSrcParts = append(scriptSrcParts, "'self'", "'wasm-unsafe-eval'")

	var sortedHashes []string
	for h := range hashes {
		sortedHashes = append(sortedHashes, h)
	}
	sort.Strings(sortedHashes)
	for _, h := range sortedHashes {
		scriptSrcParts = append(scriptSrcParts, fmt.Sprintf("'sha256-%s'", h))
	}

	cspHeaderValue = buildCSP(extraConnectSrc, scriptSrcParts...)
}

func buildCSP(extraConnectSrc []string, scriptSources ...string) string {
	scriptSrc := "'self' 'wasm-unsafe-eval'"
	if len(scriptSources) > 0 {
		scriptSrc = strings.Join(scriptSources, " ")
	}

	styleSrc := "'self' https://fonts.googleapis.com"
	fontSrc := "'self' https://fonts.gstatic.com"
	imgSrc := "'self' data: blob: https://*.googleusercontent.com"
	connectSrc := "'self' https://accounts.google.com https://oauth2.googleapis.com https://login.microsoftonline.com https://*.scw.cloud https://*.storage.googleapis.com https://*.s3.nl-ams.scw.cloud"
	workerSrc := "'self' blob:"

	assetsBase := common.Config().GetAssetsURL()
	if assetsBase != "" {
		scriptSrc += " " + assetsBase
		styleSrc += " " + assetsBase
		fontSrc += " " + assetsBase
		imgSrc += " " + assetsBase
		connectSrc += " " + assetsBase
		workerSrc += " " + assetsBase
	}

	if apiURL := common.Config().GetConfigString("API_URL"); apiURL != "" {
		connectSrc += " " + apiURL
	}
	for _, origin := range extraConnectSrc {
		if trimmed := strings.TrimSpace(origin); trimmed != "" {
			connectSrc += " " + trimmed
		}
	}

	directives := []string{
		"default-src 'self'",
		fmt.Sprintf("script-src %s", scriptSrc),
		fmt.Sprintf("style-src %s", styleSrc),
		fmt.Sprintf("font-src %s", fontSrc),
		fmt.Sprintf("img-src %s", imgSrc),
		fmt.Sprintf("connect-src %s", connectSrc),
		"frame-src 'self' blob:",
		fmt.Sprintf("worker-src %s", workerSrc),
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'self'",
	}

	return strings.Join(directives, "; ") + ";"
}
