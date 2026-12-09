//go:build !embed_assets

package main

import "io/fs"

func getStaticFS() fs.FS {
	return nil
}
