//go:build ignore

package main

import (
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func writeFixtureFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func findAndDecompress(t *testing.T, dir string, prefix string, ext string) (string, string) {
	t.Helper()
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `-[0-9a-f]{24}` + regexp.QuoteMeta(ext) + `\.zst$`)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatalf("zstd reader: %v", err)
	}
	defer dec.Close()

	for _, e := range entries {
		if re.MatchString(e.Name()) {
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatalf("read %s: %v", e.Name(), err)
			}
			plain, err := dec.DecodeAll(raw, nil)
			if err != nil {
				t.Fatalf("decompress %s: %v", e.Name(), err)
			}
			return strings.TrimSuffix(e.Name(), ".zst"), string(plain)
		}
	}
	t.Fatalf("no matching asset for prefix=%q ext=%q in %s", prefix, ext, dir)
	return "", ""
}

func readDecompressedFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatalf("zstd reader: %v", err)
	}
	defer dec.Close()
	plain, err := dec.DecodeAll(raw, nil)
	if err != nil {
		t.Fatalf("decompress %s: %v", path, err)
	}
	return string(plain)
}

func TestVersionAssetsTransitiveHashInvalidation(t *testing.T) {
	buildFixture := func(svJSON string) string {
		root := t.TempDir()
		writeFixtureFile(t, filepath.Join(root, "client", "app.html"),
			`<!doctype html><html><head><script src="/index.js" type="module"></script></head><body></body></html>`)
		writeFixtureFile(t, filepath.Join(root, "client", "public", "locales", "sv.json"), svJSON)
		writeFixtureFile(t, filepath.Join(root, "client", "public", "chunk-i18n.js"),
			`export const locale = "/locales/sv.json";`+"\n//# sourceMappingURL=chunk-i18n.js.map\n")
		writeFixtureFile(t, filepath.Join(root, "client", "public", "chunk-i18n.js.map"),
			`{"version":3,"file":"chunk-i18n.js","sources":[]}`)
		writeFixtureFile(t, filepath.Join(root, "client", "public", "index.js"),
			`import { locale } from "./chunk-i18n.js"; console.log(locale);`)
		writeFixtureFile(t, filepath.Join(root, "client", "public", "unrelated.js"),
			`export const answer = 42;`)
		return root
	}

	dir1 := buildFixture(`{"HELLO":"Hej"}`)
	dir2 := buildFixture(`{"HELLO":"Hej","READ_SKATTEKONTO":"Hämta skattekonto"}`)

	if err := versionAssets(dir1, ""); err != nil {
		t.Fatalf("versionAssets(dir1) failed: %v", err)
	}
	if err := versionAssets(dir2, ""); err != nil {
		t.Fatalf("versionAssets(dir2) failed: %v", err)
	}

	sv1, _ := findAndDecompress(t, filepath.Join(dir1, "client", "public", "locales"), "sv", ".json")
	sv2, _ := findAndDecompress(t, filepath.Join(dir2, "client", "public", "locales"), "sv", ".json")
	if sv1 == sv2 {
		t.Fatalf("expected sv hash to change, both %s", sv1)
	}

	chunk1, _ := findAndDecompress(t, filepath.Join(dir1, "client", "public"), "chunk-i18n", ".js")
	chunk2, chunk2Body := findAndDecompress(t, filepath.Join(dir2, "client", "public"), "chunk-i18n", ".js")
	if chunk1 == chunk2 {
		t.Fatalf("expected chunk-i18n hash to change when sv.json changed, both %s", chunk1)
	}
	if !strings.Contains(chunk2Body, "/locales/"+sv2) {
		t.Fatalf("expected chunk-i18n to reference %s, got %q", sv2, chunk2Body)
	}

	index1, _ := findAndDecompress(t, filepath.Join(dir1, "client", "public"), "index", ".js")
	index2, index2Body := findAndDecompress(t, filepath.Join(dir2, "client", "public"), "index", ".js")
	if index1 == index2 {
		t.Fatalf("expected index hash to change transitively when sv.json changed, both %s", index1)
	}
	if !strings.Contains(index2Body, "./"+chunk2) {
		t.Fatalf("expected index to reference %s, got %q", chunk2, index2Body)
	}

	html2 := readDecompressedFile(t, filepath.Join(dir2, "client", "public", "app.html.zst"))
	sum := sha256.Sum256([]byte(index2Body))
	wantSRI := "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
	if !strings.Contains(html2, `src="/`+index2+`"`) {
		t.Fatalf("expected app.html to reference /%s, got %q", index2, html2)
	}
	if !strings.Contains(html2, `integrity="`+wantSRI+`"`) {
		t.Fatalf("expected app.html SRI %s, got %q", wantSRI, html2)
	}

	unrel1, _ := findAndDecompress(t, filepath.Join(dir1, "client", "public"), "unrelated", ".js")
	unrel2, _ := findAndDecompress(t, filepath.Join(dir2, "client", "public"), "unrelated", ".js")
	if unrel1 != unrel2 {
		t.Fatalf("expected unrelated hash to stay stable, got %s vs %s", unrel1, unrel2)
	}
}

func TestVersionAssetsMutualCycle(t *testing.T) {
	buildFixture := func(chunkBBody string) string {
		root := t.TempDir()
		writeFixtureFile(t, filepath.Join(root, "client", "public", "chunk-a.js"),
			`import { b } from "./chunk-b.js"; export const a = b + 1;`)
		writeFixtureFile(t, filepath.Join(root, "client", "public", "chunk-b.js"), chunkBBody)
		return root
	}

	dir1 := buildFixture(`import { a } from "./chunk-a.js"; export const b = 1; export const useA = () => a;`)
	dir2 := buildFixture(`import { a } from "./chunk-a.js"; export const b = 2; export const useA = () => a;`)

	if err := versionAssets(dir1, ""); err != nil {
		t.Fatalf("versionAssets(dir1) failed: %v", err)
	}
	if err := versionAssets(dir2, ""); err != nil {
		t.Fatalf("versionAssets(dir2) failed: %v", err)
	}

	a1, a1Body := findAndDecompress(t, filepath.Join(dir1, "client", "public"), "chunk-a", ".js")
	b1, b1Body := findAndDecompress(t, filepath.Join(dir1, "client", "public"), "chunk-b", ".js")
	if a1 == b1 {
		t.Fatalf("expected distinct names for mutually importing chunks, both %s", a1)
	}
	if !strings.Contains(a1Body, "./"+b1) {
		t.Fatalf("expected %s to reference %s, got %q", a1, b1, a1Body)
	}
	if !strings.Contains(b1Body, "./"+a1) {
		t.Fatalf("expected %s to reference %s, got %q", b1, a1, b1Body)
	}

	a2, _ := findAndDecompress(t, filepath.Join(dir2, "client", "public"), "chunk-a", ".js")
	b2, _ := findAndDecompress(t, filepath.Join(dir2, "client", "public"), "chunk-b", ".js")
	if a1 == a2 {
		t.Fatalf("expected chunk-a hash to change when chunk-b changed, both %s", a1)
	}
	if b1 == b2 {
		t.Fatalf("expected chunk-b hash to change, both %s", b1)
	}
}
