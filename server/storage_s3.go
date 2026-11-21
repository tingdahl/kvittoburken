//go:build !exclude_s3 && (s3 || backend_s3 || (!gcp && !backend_gcp))

package main

import (
	"bokforing/app"
	"github.com/tingdahl/goutils/storage/s3"
)

func init() {
	app.RegisterFallbackS3Init(s3.Init)
}
