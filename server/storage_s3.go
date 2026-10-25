//go:build !exclude_s3 && (s3 || backend_s3 || (!gcp && !backend_gcp))

package main

import (
	_ "github.com/tingdahl/goutils/storage/s3"
)
