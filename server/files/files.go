package files

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"bokforing/accounting"
	"bokforing/audit"
	"bokforing/common"
	"bokforing/i18n"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/docstore"

	"google.golang.org/protobuf/proto"
)

var (
	ErrFileNotFound       = errors.New("file not found")
	ErrFileDataMissing    = errors.New("file data missing in storage")
	ErrInvalidThumbnail   = errors.New("invalid thumbnail image")
	ErrUploadSizeExceeded = errors.New("uploaded file exceeds announced or maximum allowed size")
)

var initOnce sync.Once

// Init registers files domain listeners with the accounting module.
func Init() {
	initOnce.Do(func() {
		accounting.RegisterTransactionMutationListener(func(ctx context.Context, companyId string, oldTxId int32, newTx *accounting.TransactionRowProto, accountingDoc *accounting.AccountingClient, userId string) error {
			fc, err := CreateFilesClient(ctx, companyId)
			if err != nil {
				return err
			}
			var newTxId int32
			if newTx != nil {
				newTxId = newTx.TransactionId
			}
			return fc.OnAccountingTransactionUpdated(ctx, oldTxId, newTxId, []byte(userId))
		})
	})
}

func init() {
	Init()
}

const (
	SchemaMinor                        int32 = 1
	DefaultPendingUploadMinAge               = 15 * time.Minute
	MaxIncomingAttachmentSizeBytes     int64 = 15 << 20
	MaxImageUploadSizeBytes            int64 = 3 << 20
	MaxPDFUploadSizeBytes              int64 = 15 << 20
	MaxOtherUploadSizeBytes            int64 = 3 << 20
	MaxThumbnailSizeBytes              int   = 256 << 10
	DefaultIncomingAttachmentRetention       = 90 * 24 * time.Hour
)

var (
	allowedImageExtensions = []string{".png", ".jpg", ".jpeg", ".webp", ".heic"}
	allowedOtherExtensions = []string{".txt", ".csv", ".json"}
)

// IsImageExtension returns true if the filename has an allowed image extension.
func IsImageExtension(name string) bool {
	lower := strings.ToLower(name)
	for _, ext := range allowedImageExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// IsPDFExtension returns true if the filename has a .pdf extension.
func IsPDFExtension(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".pdf")
}

// IsAllowedFileUploadExtension returns true if the filename has an approved upload extension.
func IsAllowedFileUploadExtension(name string) bool {
	if IsPDFExtension(name) || IsImageExtension(name) {
		return true
	}
	lower := strings.ToLower(name)
	for _, ext := range allowedOtherExtensions {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// MaxUploadSizeForFileName returns the maximum permitted upload size in bytes for the filename,
// or 0 if the extension is not allowed.
func MaxUploadSizeForFileName(name string) int64 {
	if IsPDFExtension(name) {
		return MaxPDFUploadSizeBytes
	}
	if IsImageExtension(name) {
		return MaxImageUploadSizeBytes
	}
	lower := strings.ToLower(name)
	for _, ext := range allowedOtherExtensions {
		if strings.HasSuffix(lower, ext) {
			return MaxOtherUploadSizeBytes
		}
	}
	return 0
}

func FilesCatalogObjectName(prefix string) string {
	cleanPrefix := strings.Trim(prefix, "/")
	return fmt.Sprintf("%s/files.v1.pb.zst", cleanPrefix)
}

func CompanyFilesCatalogObjectName(companyId string) string {
	return FilesCatalogObjectName(common.CompanyPathPrefix(companyId))
}

func FileRawObjectName(prefix string, fileId int32) string {
	cleanPrefix := strings.Trim(prefix, "/")
	return fmt.Sprintf("%s/files/%d", cleanPrefix, fileId)
}

func CompanyFileRawObjectName(companyId string, fileId int32) string {
	return FileRawObjectName(common.CompanyPathPrefix(companyId), fileId)
}

func FilesPrefix(prefix string) string {
	cleanPrefix := strings.Trim(prefix, "/")
	return fmt.Sprintf("%s/files/", cleanPrefix)
}

type FilesClient struct {
	docstore.Document
	data   FilesCatalogProto
	prefix string
}

func (f *FilesClient) Prefix() string {
	return f.prefix
}

func (f *FilesClient) auditTarget() string {
	compPrefixWithSlash := common.CompaniesPathPrefix + "/"
	if strings.HasPrefix(f.prefix, compPrefixWithSlash) {
		return strings.TrimPrefix(f.prefix, compPrefixWithSlash)
	}
	return f.prefix
}

func (f *FilesClient) ReadFromProto(data []byte) error {
	proto.Reset(&f.data)
	if data == nil {
		return nil
	}
	return proto.Unmarshal(data, &f.data)
}

func (f *FilesClient) GetSchemaMinorVersion() int32 {
	return f.data.SchemaMinorVersion
}

func (f *FilesClient) StampVersion(msg proto.Message, schemaMinor int32, commit string) {
	doc := msg.(*FilesCatalogProto)
	doc.SchemaMinorVersion = schemaMinor
	doc.LastModifiedByCommit = commit
}

func (f *FilesClient) GetDocument() *docstore.Document {
	return &f.Document
}

// CreateFilesClientForPrefix initializes the Files document for an arbitrary storage prefix directory.
func CreateFilesClientForPrefix(ctx context.Context, prefix string) (*FilesClient, error) {
	var fc FilesClient
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for files", "error", err)
		return nil, err
	}
	cleanPrefix := strings.Trim(prefix, "/")
	fc.Storage = client
	fc.ObjectName = FilesCatalogObjectName(cleanPrefix)
	fc.Client = &fc
	fc.SupportedSchemaMinor = SchemaMinor
	fc.ProtoMsg = &fc.data
	fc.prefix = cleanPrefix
	_ = fc.UpdateFromStorage()

	return &fc, nil
}

// GetFilesClientForPrefix returns the FilesClient for a given storage prefix directory.
func GetFilesClientForPrefix(ctx context.Context, prefix string) (*FilesClient, error) {
	return CreateFilesClientForPrefix(ctx, prefix)
}

// CreateFilesClient initializes the Files document for a given company ID.
func CreateFilesClient(ctx context.Context, companyId string) (*FilesClient, error) {
	return CreateFilesClientForPrefix(ctx, common.CompanyPathPrefix(companyId))
}

// GetFilesClient returns the FilesClient for a given company ID.
func GetFilesClient(ctx context.Context, companyId string) (*FilesClient, error) {
	return CreateFilesClient(ctx, companyId)
}

// WriteFileContent writes raw byte content for a file_id to the storage bucket.
func (f *FilesClient) WriteFileContent(ctx context.Context, fileId int32, data []byte) error {
	rawObj := FileRawObjectName(f.prefix, fileId)
	_, err := f.Storage.WriteRawObject(ctx, rawObj, data)
	return err
}

// ReadFileContent reads raw byte content for a file_id from the storage bucket.
func (f *FilesClient) ReadFileContent(ctx context.Context, fileId int32) ([]byte, error) {
	rawObj := FileRawObjectName(f.prefix, fileId)
	data, _, err := f.Storage.ReadRawObject(ctx, rawObj)
	return data, err
}

// RawObjectName returns the object storage key for a file ID within this catalog.
func (f *FilesClient) RawObjectName(fileId int32) string {
	return FileRawObjectName(f.prefix, fileId)
}

// GetFiles returns all ready file metadata in the catalog (excluding pending uploads).
func (f *FilesClient) GetFiles() []*FileMetadataProto {
	var ready []*FileMetadataProto
	for _, file := range f.data.Files {
		if file.Status == FileStatus_FILE_STATUS_PENDING {
			continue
		}
		ready = append(ready, file)
	}
	return ready
}

// GetFile finds a file by integer file_id (including pending uploads).
func (f *FilesClient) GetFile(fileId int32) *FileMetadataProto {
	for _, file := range f.data.Files {
		if file.FileId == fileId {
			return file
		}
	}
	return nil
}

// GetFilesByReference returns all ready files linked to a specific entity reference.
func (f *FilesClient) GetFilesByReference(refType ReferenceType, refId int32) []*FileMetadataProto {
	var matched []*FileMetadataProto
	for _, file := range f.data.Files {
		if file.Status == FileStatus_FILE_STATUS_PENDING {
			continue
		}
		if file.Reference != nil && file.Reference.Type == refType && file.Reference.Id == refId {
			matched = append(matched, file)
		}
	}
	return matched
}

func (f *FilesClient) logFileUploadAudit(ctx context.Context, meta *FileMetadataProto) {
	_ = audit.Log(ctx, f.auditTarget(), audit.AuditEntry{
		Module:       audit.ModuleFiles,
		Action:       "FILE_UPLOAD",
		HumanSummary: i18n.T(i18n.MsgAuditFileUpload, meta.Name, meta.FileId, meta.SizeBytes),
		TechnicalDetails: map[string]string{
			"file_id":    strconv.Itoa(int(meta.FileId)),
			"file_name":  meta.Name,
			"size_bytes": strconv.FormatInt(meta.SizeBytes, 10),
		},
	})
}

// AddFile adds a new file metadata record to the company catalog with sequential ID allocation.
func (f *FilesClient) AddFile(ctx context.Context, file *FileMetadataProto, userId []byte) (*FileMetadataProto, error) {
	var createdFile *FileMetadataProto
	err := f.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*FilesCatalogProto)
		now := time.Now().UnixMilli()

		file.CreatedAtUnixMs = now
		file.UpdatedAtUnixMs = now
		file.CreatedBy = userId
		file.ModifiedBy = userId

		if file.Reference == nil {
			file.Reference = &FileReferenceProto{
				Type: ReferenceType_UNASSIGNED,
				Id:   0,
			}
		}

		// Allocate sequential file_id starting from 1 across all entries (including PENDING)
		var maxId int32 = 0
		for _, item := range doc.Files {
			if item.FileId > maxId {
				maxId = item.FileId
			}
		}
		file.FileId = maxId + 1

		doc.Files = append(doc.Files, file)
		createdFile = file
		return nil
	})
	if err != nil {
		return nil, err
	}

	if createdFile.Status != FileStatus_FILE_STATUS_PENDING {
		f.logFileUploadAudit(ctx, createdFile)
	}

	return createdFile, nil
}

type objectSizer interface {
	GetObjectSize(ctx context.Context, object string) (int64, error)
}

func isObjectTooLargeErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "exceeds maximum permitted read size") || strings.Contains(msg, "too large")
}

// ConfirmFileUpload verifies the uploaded object exists in storage, does not exceed its announced
// or per-type maximum size, and transitions a PENDING file to READY.
func (f *FilesClient) ConfirmFileUpload(ctx context.Context, fileId int32, userId []byte) (*FileMetadataProto, error) {
	meta := f.GetFile(fileId)
	if meta == nil {
		_ = f.UpdateFromStorage()
		meta = f.GetFile(fileId)
		if meta == nil {
			return nil, ErrFileNotFound
		}
	}
	if meta.Status == FileStatus_FILE_STATUS_READY {
		return meta, nil
	}

	rawObj := f.RawObjectName(fileId)
	rev, err := f.Storage.GetCurrentRevision(ctx, rawObj)
	if err != nil {
		return nil, err
	}
	if rev == "" {
		return nil, ErrFileDataMissing
	}

	var actualSize int64
	if sizer, ok := f.Storage.(objectSizer); ok {
		size, sizeErr := sizer.GetObjectSize(ctx, rawObj)
		if sizeErr != nil {
			if isObjectTooLargeErr(sizeErr) {
				_ = f.Storage.DeleteObject(ctx, rawObj)
				_, _ = f.RemoveFile(ctx, fileId)
				return nil, ErrUploadSizeExceeded
			}
			if isStorageNotFoundErr(sizeErr) {
				return nil, ErrFileDataMissing
			}
			return nil, sizeErr
		}
		actualSize = size
	} else {
		data, _, readErr := f.Storage.ReadRawObject(ctx, rawObj)
		if readErr != nil {
			if isObjectTooLargeErr(readErr) {
				_ = f.Storage.DeleteObject(ctx, rawObj)
				_, _ = f.RemoveFile(ctx, fileId)
				return nil, ErrUploadSizeExceeded
			}
			if isStorageNotFoundErr(readErr) {
				return nil, ErrFileDataMissing
			}
			return nil, readErr
		}
		actualSize = int64(len(data))
	}

	if actualSize == 0 {
		_ = f.Storage.DeleteObject(ctx, rawObj)
		return nil, ErrFileDataMissing
	}

	maxAllowed := MaxUploadSizeForFileName(meta.Name)
	if (meta.SizeBytes > 0 && actualSize > meta.SizeBytes) || (maxAllowed > 0 && actualSize > maxAllowed) {
		_ = f.Storage.DeleteObject(ctx, rawObj)
		_, _ = f.RemoveFile(ctx, fileId)
		return nil, ErrUploadSizeExceeded
	}

	var (
		confirmed    *FileMetadataProto
		transitioned bool
	)
	err = f.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*FilesCatalogProto)
		now := time.Now().UnixMilli()

		for _, file := range doc.Files {
			if file.FileId == fileId {
				if file.Status == FileStatus_FILE_STATUS_PENDING {
					file.Status = FileStatus_FILE_STATUS_READY
					file.SizeBytes = actualSize
					file.UpdatedAtUnixMs = now
					file.ModifiedBy = userId
					transitioned = true
				}
				confirmed = file
				return nil
			}
		}
		return ErrFileNotFound
	})
	if err != nil {
		return nil, err
	}

	if transitioned && confirmed != nil {
		f.logFileUploadAudit(ctx, confirmed)
	}

	return confirmed, nil
}

// SetThumbnail validates and stores a micro-thumbnail image for an existing file record.
func (f *FilesClient) SetThumbnail(ctx context.Context, fileId int32, thumbnail []byte, userId []byte) error {
	if len(thumbnail) == 0 || len(thumbnail) > MaxThumbnailSizeBytes || !isValidThumbnailImage(thumbnail) {
		return ErrInvalidThumbnail
	}

	return f.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*FilesCatalogProto)
		now := time.Now().UnixMilli()

		for _, file := range doc.Files {
			if file.FileId == fileId {
				copied := make([]byte, len(thumbnail))
				copy(copied, thumbnail)
				file.Thumbnail = copied
				file.UpdatedAtUnixMs = now
				file.ModifiedBy = userId
				return nil
			}
		}
		return ErrFileNotFound
	})
}

func isValidThumbnailImage(data []byte) bool {
	if len(data) >= 12 &&
		string(data[0:4]) == "RIFF" &&
		string(data[8:12]) == "WEBP" {
		return true
	}
	if len(data) >= 8 &&
		data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 &&
		data[4] == 0x0D && data[5] == 0x0A && data[6] == 0x1A && data[7] == 0x0A {
		return true
	}
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return true
	}
	return false
}

// SetReference updates the target entity reference for a file.
func (f *FilesClient) SetReference(ctx context.Context, fileId int32, ref *FileReferenceProto, userId []byte) error {
	err := f.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*FilesCatalogProto)
		now := time.Now().UnixMilli()

		found := false
		for _, file := range doc.Files {
			if file.FileId == fileId {
				file.Reference = ref
				file.UpdatedAtUnixMs = now
				file.ModifiedBy = userId
				found = true
				break
			}
		}
		if !found {
			return ErrFileNotFound
		}
		return nil
	})
	if err != nil {
		return err
	}

	_ = audit.Log(ctx, f.auditTarget(), audit.AuditEntry{
		Module:       audit.ModuleFiles,
		Action:       "FILE_REFERENCE_UPDATE",
		HumanSummary: i18n.T(i18n.MsgAuditFileReferenceUpdate, fileId, ref.Type.String(), ref.Id),
		TechnicalDetails: map[string]string{
			"file_id":  strconv.Itoa(int(fileId)),
			"ref_type": ref.Type.String(),
			"ref_id":   strconv.Itoa(int(ref.Id)),
		},
	})

	return nil
}

// RemoveFile removes a file metadata entry from the catalog and returns the removed metadata.
func (f *FilesClient) RemoveFile(ctx context.Context, fileId int32) (*FileMetadataProto, error) {
	var removed *FileMetadataProto
	err := f.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*FilesCatalogProto)
		var updated []*FileMetadataProto
		for _, file := range doc.Files {
			if file.FileId == fileId {
				removed = file
			} else {
				updated = append(updated, file)
			}
		}
		if removed == nil {
			return ErrFileNotFound
		}
		doc.Files = updated
		return nil
	})
	if err != nil {
		return nil, err
	}

	if removed.Status != FileStatus_FILE_STATUS_PENDING {
		_ = audit.Log(ctx, f.auditTarget(), audit.AuditEntry{
			Module:       audit.ModuleFiles,
			Action:       "FILE_DELETE",
			HumanSummary: i18n.T(i18n.MsgAuditFileDelete, fileId, removed.Name),
			TechnicalDetails: map[string]string{
				"file_id": strconv.Itoa(int(fileId)),
			},
		})
	}

	return removed, nil
}

// OnAccountingTransactionUpdated re-points files referencing oldTxId to newTxId, or unassigns them if newTxId <= 0 (deleted).
func (f *FilesClient) OnAccountingTransactionUpdated(ctx context.Context, oldTxId int32, newTxId int32, userId []byte) error {
	if oldTxId <= 0 || oldTxId == newTxId {
		return nil
	}
	return f.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*FilesCatalogProto)
		now := time.Now().UnixMilli()
		for _, file := range doc.Files {
			if file.Reference != nil && file.Reference.Type == ReferenceType_TRANSACTION && file.Reference.Id == oldTxId {
				if newTxId > 0 {
					file.Reference.Id = newTxId
				} else {
					file.Reference = &FileReferenceProto{
						Type: ReferenceType_UNASSIGNED,
						Id:   0,
					}
				}
				file.UpdatedAtUnixMs = now
				file.ModifiedBy = userId
			}
		}
		return nil
	})
}

const DefaultOrphanMinAge = 48 * time.Hour

// RunMaintenance scans for orphaned files in object storage and in the catalog, cleaning them up.
func (f *FilesClient) RunMaintenance(ctx context.Context, minAge time.Duration) (int, error) {
	if minAge <= 0 {
		minAge = DefaultOrphanMinAge
	}
	_ = f.UpdateFromStorage()

	knownFiles := make(map[int32]*FileMetadataProto)
	for _, file := range f.data.Files {
		knownFiles[file.FileId] = file
	}

	prefix := FilesPrefix(f.prefix)
	storageObjects, err := f.Storage.ListObjects(ctx, prefix)
	if err != nil {
		return 0, fmt.Errorf("failed to list storage objects for maintenance: %w", err)
	}

	deletedCount := 0
	now := time.Now()
	minAgeMs := minAge.Milliseconds()

	// 1. Scan storage objects: delete raw objects that have no entry in files.pb.br AND are older than 48 hours
	for _, obj := range storageObjects {
		fileIdStr := path.Base(obj.Key)
		if fileIdStr == "" || strings.HasSuffix(obj.Key, "/") {
			continue
		}
		fileId, err := strconv.Atoi(fileIdStr)
		if err != nil {
			continue
		}

		if _, exists := knownFiles[int32(fileId)]; !exists {
			if !obj.LastModified.IsZero() && now.Sub(obj.LastModified) < minAge {
				continue
			}

			if err := f.Storage.DeleteObject(ctx, obj.Key); err == nil {
				deletedCount++
				slog.Info("Maintenance: deleted orphan raw storage object (>48h old)", "key", obj.Key, "prefix", f.prefix)
			}
		}
	}

	// 2. Scan catalog entries: if raw object does not exist and metadata is older than 48 hours, remove from catalog
	storageKeySet := make(map[int32]bool)
	for _, obj := range storageObjects {
		fileIdStr := path.Base(obj.Key)
		if fileId, err := strconv.Atoi(fileIdStr); err == nil {
			storageKeySet[int32(fileId)] = true
		}
	}

	var (
		deadCatalogEntries []int32
		stalePendingIDs    []int32
	)
	pendingMinAge := DefaultPendingUploadMinAge
	if minAge < pendingMinAge {
		pendingMinAge = minAge
	}
	pendingMinAgeMs := pendingMinAge.Milliseconds()

	for _, file := range f.data.Files {
		ageMs := now.UnixMilli() - file.CreatedAtUnixMs
		if file.Status == FileStatus_FILE_STATUS_PENDING {
			if ageMs > pendingMinAgeMs {
				deadCatalogEntries = append(deadCatalogEntries, file.FileId)
				if storageKeySet[file.FileId] {
					stalePendingIDs = append(stalePendingIDs, file.FileId)
				}
			}
			continue
		}
		if !storageKeySet[file.FileId] && ageMs > minAgeMs {
			deadCatalogEntries = append(deadCatalogEntries, file.FileId)
		}
	}

	if len(deadCatalogEntries) > 0 {
		err := f.Update(ctx, func(msg proto.Message) error {
			doc := msg.(*FilesCatalogProto)
			deadSet := make(map[int32]bool)
			for _, id := range deadCatalogEntries {
				deadSet[id] = true
			}
			var active []*FileMetadataProto
			for _, item := range doc.Files {
				if !deadSet[item.FileId] {
					active = append(active, item)
				}
			}
			doc.Files = active
			return nil
		})
		if err == nil {
			deletedCount += len(deadCatalogEntries)
			slog.Info("Maintenance: pruned dead catalog entries", "count", len(deadCatalogEntries), "prefix", f.prefix)
			for _, pendingID := range stalePendingIDs {
				_ = f.Storage.DeleteObject(ctx, FileRawObjectName(f.prefix, pendingID))
			}
		}
	}

	return deletedCount, nil
}
