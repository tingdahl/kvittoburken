//go:build embed_assets

package main

import (
	"embed"
	"io/fs"
	"log"
)

//go:embed all:embedded_assets
var embeddedAssets embed.FS

func getStaticFS() fs.FS {
	sub, err := fs.Sub(embeddedAssets, "embedded_assets")
	if err != nil {
		log.Fatalf("Failed to mount embedded frontend assets: %v", err)
	}
	return sub
}
