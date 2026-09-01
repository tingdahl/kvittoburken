package companies

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"time"

	"bokforing/common"
)

// ExportCompanyZip writes an uncompressed (zip.Store) ZIP archive of all raw storage objects
// belonging to the company under companies/{compID}/ to the provided io.Writer.
// Returns the number of files archived and any error encountered.
func ExportCompanyZip(ctx context.Context, compID int64, w io.Writer) (int, error) {
	if storageClient == nil {
		Init()
	}

	prefix := common.CompanyPathPrefix(strconv.FormatInt(compID, 10)) + "/"
	objects, err := storageClient.ListObjects(ctx, bucketName, prefix)
	if err != nil {
		return 0, fmt.Errorf("failed to list company objects for export: %w", err)
	}

	zw := zip.NewWriter(w)
	defer zw.Close()

	exportedCount := 0
	for _, obj := range objects {
		data, _, err := storageClient.ReadRawObject(ctx, bucketName, obj.Key)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to read raw object for zip export", "key", obj.Key, "error", err)
			continue
		}

		header := &zip.FileHeader{
			Name:     obj.Key,
			Method:   zip.Store,
			Modified: obj.LastModified,
		}
		if header.Modified.IsZero() {
			header.Modified = time.Now()
		}

		f, err := zw.CreateHeader(header)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to create zip entry header", "key", obj.Key, "error", err)
			continue
		}

		if _, err := f.Write(data); err != nil {
			return exportedCount, fmt.Errorf("failed to write zip entry for %s: %w", obj.Key, err)
		}
		exportedCount++
	}

	if err := zw.Close(); err != nil {
		return exportedCount, fmt.Errorf("failed to close zip archive: %w", err)
	}

	return exportedCount, nil
}
