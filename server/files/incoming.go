package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"bokforing/common"
	"github.com/aws/smithy-go"
	"github.com/tingdahl/goutils/storage"

	"google.golang.org/protobuf/proto"
)

const (
	pdfMagicHeader      = "%PDF-"
	pdfHeaderSearchSize = 1024
)

var (
	pngMagicHeader  = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	jpegMagicHeader = []byte{0xFF, 0xD8, 0xFF}

	errIncomingAlreadyReady  = errors.New("incoming file already ready")
	errIncomingInProgress    = errors.New("incoming file import in progress")
	errIncomingTakeoverStale = errors.New("incoming file pending claim is stale")

	ErrInvalidIncomingAttachment = errors.New("invalid incoming attachment")
)

// IncomingClaimStatus describes the outcome of claiming an incoming attachment for ingestion.
type IncomingClaimStatus int

const (
	// IncomingClaimCreated means this caller won the CAS race and created a new PENDING entry.
	IncomingClaimCreated IncomingClaimStatus = iota
	// IncomingClaimAlreadyReady means another pod already imported and confirmed this file as READY.
	IncomingClaimAlreadyReady
	// IncomingClaimInProgress means another pod recently claimed this file as PENDING and is still importing it.
	IncomingClaimInProgress
	// IncomingClaimTakeoverStale means a prior PENDING claim expired and this caller may finish importing it.
	IncomingClaimTakeoverStale
)

// SanitizeFileName cleans and validates a file name to prevent path traversal and control character exploits.
func SanitizeFileName(name string) (string, bool) {
	clean := strings.TrimSpace(name)
	clean = strings.ReplaceAll(clean, "\\", "/")
	for strings.Contains(clean, "//") {
		clean = strings.ReplaceAll(clean, "//", "/")
	}
	clean = path.Base(clean)

	if clean == "" || clean == "." || clean == "/" || clean == ".." {
		return "", false
	}
	if len(clean) > 255 {
		return "", false
	}
	for _, r := range clean {
		if r < 32 || r == 127 {
			return "", false
		}
	}
	return clean, true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func looksLikeUUIDOrHexToken(s string) bool {
	if len(s) < 8 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex && c != '-' {
			return false
		}
	}
	return true
}

// ExtractIncomingObjectInfo extracts a sanitized filename and arrival timestamp (unix ms)
// from an incoming object key formatted as:
// incoming_attachments/<tenant_id>/<timestamp_ms>_<uuid>_<sanitized_filename>
// Falls back to obj.LastModified.UnixMilli() if the key lacks a numeric timestamp prefix.
func ExtractIncomingObjectInfo(obj storage.StorageObject) (name string, createdAtUnixMs int64, ok bool) {
	base := path.Base(obj.Key)
	candidate := base
	var parsedTs int64

	parts := strings.SplitN(base, "_", 3)
	if len(parts) == 3 && isAllDigits(parts[0]) && looksLikeUUIDOrHexToken(parts[1]) {
		if ts, err := strconv.ParseInt(parts[0], 10, 64); err == nil && ts > 0 {
			parsedTs = ts
			candidate = parts[2]
		}
	}

	sanitized, valid := SanitizeFileName(candidate)
	if !valid {
		return "", 0, false
	}

	if parsedTs > 0 {
		createdAtUnixMs = parsedTs
	} else if !obj.LastModified.IsZero() {
		createdAtUnixMs = obj.LastModified.UnixMilli()
	} else {
		createdAtUnixMs = time.Now().UnixMilli()
	}

	return sanitized, createdAtUnixMs, true
}

// ValidateIncomingAttachment checks size, extension, and matching magic bytes for an emailed attachment.
func ValidateIncomingAttachment(name string, data []byte) error {
	if len(data) == 0 || int64(len(data)) > MaxIncomingAttachmentSizeBytes {
		return fmt.Errorf("%w: invalid size %d", ErrInvalidIncomingAttachment, len(data))
	}

	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".pdf"):
		header := data
		if len(header) > pdfHeaderSearchSize {
			header = header[:pdfHeaderSearchSize]
		}
		if !bytes.Contains(header, []byte(pdfMagicHeader)) {
			return fmt.Errorf("%w: missing PDF header", ErrInvalidIncomingAttachment)
		}
		return nil
	case strings.HasSuffix(lower, ".png"):
		if !bytes.HasPrefix(data, pngMagicHeader) {
			return fmt.Errorf("%w: missing PNG header", ErrInvalidIncomingAttachment)
		}
		return nil
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		if !bytes.HasPrefix(data, jpegMagicHeader) {
			return fmt.Errorf("%w: missing JPEG header", ErrInvalidIncomingAttachment)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported extension for %q", ErrInvalidIncomingAttachment, name)
	}
}

func isStorageNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if msg == "storage: object doesn't exist" || strings.Contains(msg, "doesn't exist") || strings.Contains(strings.ToLower(msg), "not found") {
		return true
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		if apiErr.ErrorCode() == "NoSuchKey" || apiErr.ErrorCode() == "NotFound" {
			return true
		}
	}
	return false
}

// ClaimIncomingFile atomically claims an incoming email attachment in the company catalog using
// (name, size_bytes, created_at_unix_ms) as the deterministic idempotency key.
// Because docstore.Update aborts without writing on non-nil errors and retries on CAS revision
// conflicts, concurrent pods racing to import the same object will never create duplicate entries.
func (f *FilesClient) ClaimIncomingFile(ctx context.Context, name string, sizeBytes int64, createdAtUnixMs int64, userId []byte) (*FileMetadataProto, IncomingClaimStatus, error) {
	var (
		claimed  *FileMetadataProto
		existing *FileMetadataProto
	)

	err := f.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*FilesCatalogProto)
		now := time.Now().UnixMilli()

		for _, item := range doc.Files {
			if item.Name == name && item.SizeBytes == sizeBytes && item.CreatedAtUnixMs == createdAtUnixMs {
				existing = proto.Clone(item).(*FileMetadataProto)
				if item.Status != FileStatus_FILE_STATUS_PENDING {
					return errIncomingAlreadyReady
				}
				refUpdatedMs := item.UpdatedAtUnixMs
				if refUpdatedMs == 0 {
					refUpdatedMs = item.CreatedAtUnixMs
				}
				if now-refUpdatedMs >= DefaultPendingUploadMinAge.Milliseconds() {
					return errIncomingTakeoverStale
				}
				return errIncomingInProgress
			}
		}

		var maxId int32 = 0
		for _, item := range doc.Files {
			if item.FileId > maxId {
				maxId = item.FileId
			}
		}

		entry := &FileMetadataProto{
			FileId:          maxId + 1,
			Name:            name,
			SizeBytes:       sizeBytes,
			Reference:       &FileReferenceProto{Type: ReferenceType_UNASSIGNED, Id: 0},
			Status:          FileStatus_FILE_STATUS_PENDING,
			CreatedAtUnixMs: createdAtUnixMs,
			UpdatedAtUnixMs: now,
			CreatedBy:       userId,
			ModifiedBy:      userId,
		}
		doc.Files = append(doc.Files, entry)
		claimed = proto.Clone(entry).(*FileMetadataProto)
		return nil
	})

	switch {
	case err == nil:
		return claimed, IncomingClaimCreated, nil
	case errors.Is(err, errIncomingAlreadyReady):
		return existing, IncomingClaimAlreadyReady, nil
	case errors.Is(err, errIncomingInProgress):
		return existing, IncomingClaimInProgress, nil
	case errors.Is(err, errIncomingTakeoverStale):
		return existing, IncomingClaimTakeoverStale, nil
	default:
		return nil, 0, err
	}
}

// IngestIncomingAttachments checks incoming_attachments/<companyId>/, validates and claims each
// attachment idempotently via optimistic concurrency, writes raw bytes, confirms READY status,
// and only deletes the source incoming object after confirmation succeeds.
func (f *FilesClient) IngestIncomingAttachments(ctx context.Context, companyId string, userId []byte) (int, error) {
	prefix := common.IncomingAttachmentsPrefix(companyId)
	objects, err := f.Storage.ListObjects(ctx, prefix)
	if err != nil {
		return 0, fmt.Errorf("failed to list incoming attachments: %w", err)
	}
	if len(objects) == 0 {
		return 0, nil
	}

	sort.SliceStable(objects, func(i, j int) bool {
		if !objects[i].LastModified.Equal(objects[j].LastModified) {
			return objects[i].LastModified.Before(objects[j].LastModified)
		}
		return objects[i].Key < objects[j].Key
	})

	ingestedCount := 0
	for _, obj := range objects {
		if strings.HasSuffix(obj.Key, "/") {
			continue
		}

		data, _, err := f.Storage.ReadRawObject(ctx, obj.Key)
		if err != nil {
			if isStorageNotFoundErr(err) {
				// Another pod already finished and deleted this incoming object.
				continue
			}
			slog.WarnContext(ctx, "Failed to read incoming attachment", "key", obj.Key, "companyId", companyId, "error", err)
			continue
		}

		name, createdAtUnixMs, ok := ExtractIncomingObjectInfo(obj)
		if !ok {
			slog.WarnContext(ctx, "Deleting incoming attachment with invalid filename", "key", obj.Key, "companyId", companyId)
			_ = f.Storage.DeleteObject(ctx, obj.Key)
			continue
		}

		if err := ValidateIncomingAttachment(name, data); err != nil {
			slog.WarnContext(ctx, "Deleting invalid incoming attachment", "key", obj.Key, "companyId", companyId, "name", name, "error", err)
			_ = f.Storage.DeleteObject(ctx, obj.Key)
			continue
		}

		name, data, err = OptimizeIncomingImage(name, data)
		if err != nil {
			slog.WarnContext(ctx, "Deleting invalid or oversized incoming image", "key", obj.Key, "companyId", companyId, "name", name, "error", err)
			_ = f.Storage.DeleteObject(ctx, obj.Key)
			continue
		}

		claimed, status, err := f.ClaimIncomingFile(ctx, name, int64(len(data)), createdAtUnixMs, userId)
		if err != nil {
			slog.WarnContext(ctx, "Failed to claim incoming attachment", "key", obj.Key, "companyId", companyId, "name", name, "error", err)
			continue
		}

		switch status {
		case IncomingClaimAlreadyReady:
			// Already safely imported and confirmed by another pod; clean up any leftover source object.
			if delErr := f.Storage.DeleteObject(ctx, obj.Key); delErr != nil && !isStorageNotFoundErr(delErr) {
				slog.WarnContext(ctx, "Failed to delete already-imported incoming attachment", "key", obj.Key, "companyId", companyId, "error", delErr)
			}
			continue

		case IncomingClaimInProgress:
			// Another pod is currently importing this object; leave it untouched in incoming.
			continue

		case IncomingClaimCreated, IncomingClaimTakeoverStale:
			needWrite := true
			if status == IncomingClaimTakeoverStale {
				if rev, revErr := f.Storage.GetCurrentRevision(ctx, f.RawObjectName(claimed.FileId)); revErr == nil && rev != "" {
					needWrite = false
				}
			}

			if needWrite {
				if err := f.WriteFileContent(ctx, claimed.FileId, data); err != nil {
					slog.ErrorContext(ctx, "Failed to write incoming attachment content", "key", obj.Key, "companyId", companyId, "fileId", claimed.FileId, "error", err)
					if status == IncomingClaimCreated {
						_, _ = f.RemoveFile(ctx, claimed.FileId)
					}
					continue
				}
			}

			if _, err := f.ConfirmFileUpload(ctx, claimed.FileId, userId); err != nil {
				slog.ErrorContext(ctx, "Failed to confirm incoming attachment upload", "key", obj.Key, "companyId", companyId, "fileId", claimed.FileId, "error", err)
				if status == IncomingClaimCreated && errors.Is(err, ErrFileDataMissing) {
					_, _ = f.RemoveFile(ctx, claimed.FileId)
				}
				continue
			}

			// Only delete the source incoming object after ConfirmFileUpload has committed READY status.
			if err := f.Storage.DeleteObject(ctx, obj.Key); err != nil && !isStorageNotFoundErr(err) {
				slog.WarnContext(ctx, "Failed to delete incoming attachment after ingest; next check will clean up idempotently", "key", obj.Key, "companyId", companyId, "fileId", claimed.FileId, "error", err)
			}
			ingestedCount++
		}
	}

	return ingestedCount, nil
}

// RunIncomingMaintenance removes stale uncollected objects in incoming_attachments/ older than 90 days.
// It is a no-op when INCOMING_EMAIL_DOMAIN is not configured.
func RunIncomingMaintenance(ctx context.Context) error {
	if strings.TrimSpace(common.Config().GetConfigString(common.EnvIncomingEmailDomain)) == "" {
		return nil
	}

	sc, err := storage.NewStorageClient()
	if err != nil {
		return fmt.Errorf("failed to create storage client for incoming maintenance: %w", err)
	}

	prefix := common.IncomingAttachmentsPathPrefix + "/"
	objects, err := sc.ListObjects(ctx, prefix)
	if err != nil {
		return fmt.Errorf("failed to list incoming attachments for maintenance: %w", err)
	}

	now := time.Now()
	deletedCount := 0
	for _, obj := range objects {
		if strings.HasSuffix(obj.Key, "/") || obj.LastModified.IsZero() {
			continue
		}
		if now.Sub(obj.LastModified) < DefaultIncomingAttachmentRetention {
			continue
		}
		if err := sc.DeleteObject(ctx, obj.Key); err != nil {
			slog.WarnContext(ctx, "Incoming maintenance: failed to delete expired object", "key", obj.Key, "error", err)
			continue
		}
		deletedCount++
	}

	if deletedCount > 0 {
		slog.InfoContext(ctx, "Incoming maintenance: deleted expired incoming attachments", "count", deletedCount)
	}
	return nil
}
