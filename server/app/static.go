//go:build !exclude_static && !no_static

package app

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	pathpkg "path"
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

const (
	appEntryFile = "app.html"
	appEntryPath = "/app"
)

var (
	cspHeaderValue   string
	hashedAssetRegex = regexp.MustCompile(`[-.][0-9a-f]{24}\.(js|mjs|css|svg|json|js\.map|mjs\.map)$`)
)

func initStatic(srv *webServer, staticFS fs.FS, extraConnectSrc ...string) {
	if staticFS != nil {
		srv.staticFS = staticFS
		initCSPFS(srv.staticFS, extraConnectSrc...)
		return
	}

	publicDir := "./client/public"
	if _, err := os.Stat("/app/client/public"); err == nil {
		publicDir = "/app/client/public"
	}
	srv.publicDir = filepath.Clean(publicDir)
	srv.staticFS = os.DirFS(srv.publicDir)
	initCSPFS(srv.staticFS, extraConnectSrc...)
}

func (s *webServer) getStaticFS() fs.FS {
	if s.staticFS != nil {
		return s.staticFS
	}
	if s.publicDir != "" {
		return os.DirFS(s.publicDir)
	}
	return nil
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

func (s *webServer) serveStaticAsset(w http.ResponseWriter, r *http.Request, relPath string) {
	fsys := s.getStaticFS()
	if fsys == nil {
		http.NotFound(w, r)
		return
	}

	relPath = strings.TrimPrefix(pathpkg.Clean("/"+relPath), "/")
	if relPath == "" || !fs.ValidPath(relPath) {
		http.NotFound(w, r)
		return
	}

	acceptEncoding := r.Header.Get("Accept-Encoding")
	supportsZstd := strings.Contains(acceptEncoding, "zstd")

	zstPath := relPath + ".zst"
	hasZst := false
	if fi, err := fs.Stat(fsys, zstPath); err == nil && !fi.IsDir() {
		hasZst = true
	}

	hasUncompressed := false
	if fi, err := fs.Stat(fsys, relPath); err == nil && !fi.IsDir() {
		hasUncompressed = true
	}

	if !hasZst && !hasUncompressed {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Vary", "Accept-Encoding")

	base := pathpkg.Base(relPath)
	if hashedAssetRegex.MatchString(base) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if strings.HasSuffix(base, ".html") {
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}

	ext := pathpkg.Ext(relPath)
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
		http.ServeFileFS(w, r, fsys, zstPath)
		return
	}

	if hasUncompressed {
		http.ServeFileFS(w, r, fsys, relPath)
		return
	}

	if hasZst {
		compressedBytes, err := fs.ReadFile(fsys, zstPath)
		if err == nil {
			decompressed, err := storage.DecompressZstd(compressedBytes)
			if err == nil {
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(decompressed)))
				_, _ = w.Write(decompressed)
				return
			}
		}
	}

	http.NotFound(w, r)
}

func (s *webServer) handleSPA(w http.ResponseWriter, r *http.Request) {
	reqPath := r.URL.Path

	if strings.Contains(reqPath, "\x00") || strings.ContainsRune(reqPath, '\\') {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	for _, rawSeg := range strings.Split(reqPath, "/") {
		if rawSeg == ".." {
			http.Error(w, common.Forbidden, http.StatusForbidden)
			return
		}
	}

	cleanPath := pathpkg.Clean("/" + reqPath)
	relPath := strings.TrimPrefix(cleanPath, "/")

	for _, segment := range strings.Split(relPath, "/") {
		if strings.HasPrefix(segment, ".") && segment != "." && segment != ".." && segment != "" {
			http.NotFound(w, r)
			return
		}
	}

	lower := strings.ToLower(relPath)
	blockedExts := []string{".ts", ".go", ".env", ".pb", ".git", ".bak", ".mod", ".sum", ".yaml", ".yml", ".toml", ".sh", ".sql"}
	for _, ext := range blockedExts {
		if strings.HasSuffix(lower, ext) {
			http.NotFound(w, r)
			return
		}
	}

	fsys := s.getStaticFS()
	if fsys == nil {
		http.NotFound(w, r)
		return
	}

	if reqPath != "/" && !strings.Contains(reqPath, ".") && !strings.HasPrefix(reqPath, "/api/") {
		htmlRel := relPath + ".html"
		if fs.ValidPath(htmlRel) {
			if fi, err := fs.Stat(fsys, htmlRel); err == nil && !fi.IsDir() {
				s.serveStaticAsset(w, r, htmlRel)
				return
			}
			if fi, err := fs.Stat(fsys, htmlRel+".zst"); err == nil && !fi.IsDir() {
				s.serveStaticAsset(w, r, htmlRel)
				return
			}
		}
		s.serveStaticAsset(w, r, appEntryFile)
		return
	}

	if reqPath == "/" || relPath == "" {
		target := appEntryPath
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusFound)
		return
	}

	s.serveStaticAsset(w, r, relPath)
}

func initCSP(publicDir string, extraConnectSrc ...string) {
	initCSPFS(os.DirFS(publicDir), extraConnectSrc...)
}

func initCSPFS(fsys fs.FS, extraConnectSrc ...string) {
	reScript := regexp.MustCompile(`(?s)<script(?:\s+[^>]*)?>(.*?)</script>`)
	hashes := make(map[string]bool)

	if fsys != nil {
		files, err := fs.ReadDir(fsys, ".")
		if err == nil {
			for _, f := range files {
				if f.IsDir() {
					continue
				}
				name := f.Name()
				var content []byte
				var err error
				if strings.HasSuffix(name, ".html") {
					content, err = fs.ReadFile(fsys, name)
				} else if strings.HasSuffix(name, ".html.zst") {
					raw, rErr := fs.ReadFile(fsys, name)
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
