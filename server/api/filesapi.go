package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"bokforing/common"
	"bokforing/companies"
	"bokforing/files"
	"bokforing/users"
	"github.com/tingdahl/goutils/httputil"
	"github.com/tingdahl/goutils/storage"

	"google.golang.org/protobuf/proto"
)

func HandleFilesRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// files.v1.pb.zst (file catalog with inlined thumbnails)
	mux.Handle("GET /api/v1/companies/{compid}/files", middleware(http.HandlerFunc(handleGetFilesCatalog)))

	// Request upload pre-signed URL + register file metadata
	mux.Handle("POST /api/v1/companies/{compid}/files/request-upload", middleware(http.HandlerFunc(handleRequestFileUpload)))

	// Confirm uploaded binary exists and promote PENDING file to READY
	mux.Handle("POST /api/v1/companies/{compid}/files/{fileid}/confirm", middleware(http.HandlerFunc(handleConfirmFileUpload)))

	// Update reference (link/unlink file to transaction)
	mux.Handle("PUT /api/v1/companies/{compid}/files/{fileid}/reference", middleware(http.HandlerFunc(handleUpdateFileReference)))

	// Update backfilled micro-thumbnail for an existing file
	mux.Handle("PUT /api/v1/companies/{compid}/files/{fileid}/thumbnail", middleware(http.HandlerFunc(handleUpdateFileThumbnail)))

	// Get download/view pre-signed URL for raw file
	mux.Handle("GET /api/v1/companies/{compid}/files/{fileid}/download", middleware(http.HandlerFunc(handleGetFileDownloadLink)))

	// Delete file
	mux.Handle("DELETE /api/v1/companies/{compid}/files/{fileid}", middleware(http.HandlerFunc(handleDeleteFile)))
}

// getFileIDFromRequest extracts the file ID from the route path parameter.
func getFileIDFromRequest(r *http.Request) (int32, error) {
	return httputil.GetInt32Param(r, fileIdRouteParam)
}

func createFilesClientHelper(ctx context.Context, compid string, w http.ResponseWriter) *files.FilesClient {
	filesClient, err := files.CreateFilesClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create files client", "error", err)
		http.Error(w, "Failed to access files catalog", http.StatusInternalServerError)
		return nil
	}

	return filesClient
}

func createStorageClientHelper(w http.ResponseWriter) (storage.StorageClient, error) {
	storageClient, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to initialize storage client", "error", err)
		http.Error(w, "Storage unavailable", http.StatusInternalServerError)
		return nil, err
	}
	return storageClient, nil
}

func shouldIngestIncomingAttachments(ctx context.Context, compIDInt int64, user *users.User) bool {
	if strings.TrimSpace(common.Config().GetConfigString(common.EnvIncomingEmailDomain)) == "" {
		return false
	}
	if user == nil || !user.MayWriteCompany(compIDInt) {
		return false
	}
	allowed, err := GetAccessChecker().CanWriteCompany(ctx, user, compIDInt)
	if err != nil || !allowed {
		return false
	}
	comp, err := companies.CreateCompanyClient(ctx, compIDInt)
	if err != nil || !comp.IsWritable() {
		return false
	}
	return true
}

func handleGetFilesCatalog(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyReadPermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	if compIDInt, err := strconv.ParseInt(compid, 10, 64); err == nil {
		if shouldIngestIncomingAttachments(ctx, compIDInt, users.GetUser(ctx)) {
			if filesClient, err := files.CreateFilesClient(ctx, compid); err == nil {
				if _, ingestErr := filesClient.IngestIncomingAttachments(ctx, compid, []byte(userid)); ingestErr != nil {
					slog.WarnContext(ctx, "Failed to ingest incoming email attachments", "companyId", compid, "error", ingestErr)
				}
			}
		}
	}

	storageClient, err := createStorageClientHelper(w)
	if err != nil {
		return
	}

	objectName := files.CompanyFilesCatalogObjectName(compid)
	rev, _ := storageClient.GetCurrentRevision(ctx, objectName)
	if rev == "" {
		// files.v1.pb.zst does not exist yet (e.g. existing company); initialize empty catalog in storage
		filesClient, err := files.CreateFilesClient(ctx, compid)
		if err == nil {
			_ = filesClient.Update(ctx, func(msg proto.Message) error {
				return nil
			})
		}
	}

	_ = httputil.ServeSignedURL(w, r, nil, objectName, httputil.DefaultSignedURLValiditySeconds)
}

const (
	errKeyInvalidFileName    = "ERROR_INVALID_FILE_NAME"
	errKeyInvalidFileType    = "ERROR_INVALID_FILE_TYPE"
	errKeyInvalidFileSize    = "ERROR_INVALID_FILE_SIZE"
	errKeyImageTooLarge      = "ERROR_IMAGE_TOO_LARGE"
	errKeyPDFTooLarge        = "ERROR_PDF_TOO_LARGE"
	errKeyUploadSizeExceeded = "ERROR_UPLOAD_SIZE_EXCEEDED"
)

// sanitizeFileName cleans and validates user-submitted file names to prevent path traversal and control character exploits.
func sanitizeFileName(name string) (string, bool) {
	return files.SanitizeFileName(name)
}

func handleRequestFileUpload(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req files.RequestFileUploadRequestProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	sanitizedName, ok := sanitizeFileName(req.Name)
	if !ok {
		WriteValidationError(w, errKeyInvalidFileName, "Invalid file name")
		return
	}

	if !files.IsAllowedFileUploadExtension(sanitizedName) {
		WriteValidationError(w, errKeyInvalidFileType, "Unsupported file type. Allowed: PDF, PNG, JPG, JPEG, WEBP, TXT, CSV, JSON, HEIC")
		return
	}

	maxAllowed := files.MaxUploadSizeForFileName(sanitizedName)
	if req.SizeBytes <= 0 {
		WriteValidationError(w, errKeyInvalidFileSize, "File size must be greater than 0")
		return
	}
	if req.SizeBytes > maxAllowed {
		switch {
		case files.IsImageExtension(sanitizedName):
			WriteValidationError(w, errKeyImageTooLarge, "Image file size must be 3 MB or less")
		case files.IsPDFExtension(sanitizedName):
			WriteValidationError(w, errKeyPDFTooLarge, "PDF file size must be 15 MB or less")
		default:
			WriteValidationError(w, errKeyInvalidFileSize, "File size must be 3 MB or less")
		}
		return
	}

	filesClient := createFilesClientHelper(ctx, compid, w)
	if filesClient == nil {
		return
	}

	meta := &files.FileMetadataProto{
		Name:      sanitizedName,
		SizeBytes: req.SizeBytes,
		Thumbnail: req.Thumbnail,
		Reference: req.Reference,
		Status:    files.FileStatus_FILE_STATUS_PENDING,
	}

	registered, err := filesClient.AddFile(ctx, meta, []byte(userid))
	if err != nil {
		slog.Error("Failed to register file in catalog", "error", err)
		http.Error(w, "Failed to register file", http.StatusInternalServerError)
		return
	}

	rawObjectName := files.CompanyFileRawObjectName(compid, registered.FileId)
	contentType := storage.ContentTypeFromKey(strings.ToLower(sanitizedName))

	storageClient, err := createStorageClientHelper(w)
	if err != nil {
		_, _ = filesClient.RemoveFile(ctx, registered.FileId)
		return
	}

	// 5-minute pre-signed upload URL
	uploadUrl, err := storageClient.GetUploadLink(ctx, rawObjectName, 300, contentType)
	if err != nil {
		_, _ = filesClient.RemoveFile(ctx, registered.FileId)
		slog.Error("Failed to generate upload link", "error", err, "object", rawObjectName)
		http.Error(w, "Failed to generate upload link", http.StatusInternalServerError)
		return
	}

	resp := &files.RequestFileUploadResponseProto{
		FileId:    registered.FileId,
		UploadUrl: uploadUrl,
	}
	respData, err := proto.Marshal(resp)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.WriteHeader(http.StatusOK)
	w.Write(respData)
}

func handleConfirmFileUpload(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()
	fileId, err := getFileIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid file ID", http.StatusBadRequest)
		return
	}

	filesClient := createFilesClientHelper(ctx, compid, w)
	if filesClient == nil {
		return
	}

	if _, err := filesClient.ConfirmFileUpload(ctx, fileId, []byte(userid)); err != nil {
		if errors.Is(err, files.ErrFileNotFound) {
			http.Error(w, common.FileNotFoundError, http.StatusNotFound)
			return
		}
		if errors.Is(err, files.ErrFileDataMissing) {
			http.Error(w, "Uploaded file data not found in storage", http.StatusConflict)
			return
		}
		if errors.Is(err, files.ErrUploadSizeExceeded) {
			WriteApiError(w, http.StatusRequestEntityTooLarge, errKeyUploadSizeExceeded, "Uploaded file exceeds announced or maximum allowed size")
			return
		}
		slog.Error("Failed to confirm file upload", "error", err, "fileId", fileId)
		http.Error(w, "Failed to confirm file upload", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleUpdateFileReference(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()
	fileId, err := getFileIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid file ID", http.StatusBadRequest)
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req files.UpdateFileReferenceRequestProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	filesClient := createFilesClientHelper(ctx, compid, w)
	if filesClient == nil {
		return
	}

	ref := &files.FileReferenceProto{
		Type: req.Type,
		Id:   req.Id,
	}

	if err := filesClient.SetReference(ctx, fileId, ref, []byte(userid)); err != nil {
		if err == files.ErrFileNotFound {
			http.Error(w, common.FileNotFoundError, http.StatusNotFound)
			return
		}
		slog.Error("Failed to update file reference", "error", err)
		http.Error(w, "Failed to update reference", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleUpdateFileThumbnail(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()
	fileId, err := getFileIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid file ID", http.StatusBadRequest)
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, int64(files.MaxThumbnailSizeBytes)+4096)
	if err != nil {
		return
	}

	var req files.UpdateFileThumbnailRequestProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	filesClient := createFilesClientHelper(ctx, compid, w)
	if filesClient == nil {
		return
	}

	if err := filesClient.SetThumbnail(ctx, fileId, req.Thumbnail, []byte(userid)); err != nil {
		if errors.Is(err, files.ErrFileNotFound) {
			http.Error(w, common.FileNotFoundError, http.StatusNotFound)
			return
		}
		if errors.Is(err, files.ErrInvalidThumbnail) {
			WriteValidationError(w, "ERROR_INVALID_THUMBNAIL", "Invalid thumbnail image")
			return
		}
		slog.Error("Failed to update file thumbnail", "error", err, "fileId", fileId)
		http.Error(w, "Failed to update thumbnail", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleGetFileDownloadLink(w http.ResponseWriter, r *http.Request) {
	permitted, compid, _ := hasCompanyReadPermission(w, r)
	if !permitted {
		return
	}
	fileId, err := getFileIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid file ID", http.StatusBadRequest)
		return
	}

	_ = httputil.ServeSignedURL(w, r, nil, files.CompanyFileRawObjectName(compid, fileId), httputil.DefaultSignedURLValiditySeconds)
}

func handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	permitted, compid, _ := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()
	fileId, err := getFileIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid file ID", http.StatusBadRequest)
		return
	}

	filesClient := createFilesClientHelper(ctx, compid, w)
	if filesClient == nil {
		return
	}

	_, err = filesClient.RemoveFile(ctx, fileId)
	if err != nil {
		if err == files.ErrFileNotFound {
			http.Error(w, common.FileNotFoundError, http.StatusNotFound)
			return
		}
		slog.Error("Failed to remove file from catalog", "error", err)
		http.Error(w, "Failed to remove file", http.StatusInternalServerError)
		return
	}

	storageClient, err := createStorageClientHelper(w)
	if err == nil {
		rawObjectName := files.CompanyFileRawObjectName(compid, fileId)
		_ = storageClient.DeleteObject(ctx, rawObjectName)
	}

	w.WriteHeader(http.StatusOK)
}
