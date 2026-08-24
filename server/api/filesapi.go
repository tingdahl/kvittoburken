package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"bokforing/companies"
	"bokforing/files"
	"bokforing/storage"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

func HandleFilesRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// files.pb.br (file catalog with inlined thumbnails)
	mux.Handle("GET /api/v1/companies/{compid}/files", middleware(http.HandlerFunc(handleGetFilesCatalog)))

	// Request upload pre-signed URL + register file metadata
	mux.Handle("POST /api/v1/companies/{compid}/files/request-upload", middleware(http.HandlerFunc(handleRequestFileUpload)))

	// Update reference (link/unlink file to transaction)
	mux.Handle("PUT /api/v1/companies/{compid}/files/{fileid}/reference", middleware(http.HandlerFunc(handleUpdateFileReference)))

	// Get download/view pre-signed URL for raw file
	mux.Handle("GET /api/v1/companies/{compid}/files/{fileid}/download", middleware(http.HandlerFunc(handleGetFileDownloadLink)))

	// Delete file
	mux.Handle("DELETE /api/v1/companies/{compid}/files/{fileid}", middleware(http.HandlerFunc(handleDeleteFile)))
}

func handleGetFilesCatalog(w http.ResponseWriter, r *http.Request) {
	permitted, compid, _ := hasCompanyReadPermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	storageClient, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to initialize storage client", "error", err)
		http.Error(w, "Storage unavailable", http.StatusInternalServerError)
		return
	}

	objectName := companies.FilesCatalogObjectName(compid)
	rev, _ := storageClient.GetCurrentRevision(ctx, storage.BucketName, objectName)
	if rev == "" {
		// files.pb.br does not exist yet (e.g. existing company); initialize empty catalog in storage
		filesClient, err := files.CreateFilesClient(ctx, compid)
		if err == nil {
			_ = filesClient.Update(ctx, func(msg proto.Message) error {
				return nil
			})
		}
	}

	url, err := storageClient.GetObjectLink(ctx, storage.BucketName, objectName, 60, "")
	if err != nil {
		slog.Error("Failed to generate files catalog link", "error", err, "object", objectName)
		http.Error(w, "Failed to get file link", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"url": url})
}

func handleRequestFileUpload(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusInternalServerError)
		return
	}

	var req files.RequestFileUploadRequestProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf payload", http.StatusBadRequest)
		return
	}

	if req.Name == "" {
		http.Error(w, "File name is required", http.StatusBadRequest)
		return
	}

	fileId := uuid.New().String()
	rawObjectName := companies.FileRawObjectName(compid, fileId)
	contentType := storage.ContentTypeFromKey(req.Name)

	storageClient, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to initialize storage client", "error", err)
		http.Error(w, "Storage unavailable", http.StatusInternalServerError)
		return
	}

	// 5-minute pre-signed upload URL
	uploadUrl, err := storageClient.GetUploadLink(ctx, storage.BucketName, rawObjectName, 300, contentType)
	if err != nil {
		slog.Error("Failed to generate upload link", "error", err, "object", rawObjectName)
		http.Error(w, "Failed to generate upload link", http.StatusInternalServerError)
		return
	}

	filesClient, err := files.CreateFilesClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create files client", "error", err)
		http.Error(w, "Failed to access files catalog", http.StatusInternalServerError)
		return
	}

	meta := &files.FileMetadataProto{
		FileId:    fileId,
		Name:      req.Name,
		SizeBytes: req.SizeBytes,
		Thumbnail: req.Thumbnail,
		Reference: req.Reference,
	}

	if err := filesClient.AddFile(ctx, meta, []byte(userid)); err != nil {
		slog.Error("Failed to register file in catalog", "error", err)
		http.Error(w, "Failed to register file", http.StatusInternalServerError)
		return
	}

	resp := &files.RequestFileUploadResponseProto{
		FileId:    fileId,
		UploadUrl: uploadUrl,
	}
	respData, err := proto.Marshal(resp)
	if err != nil {
		slog.Error("Failed to marshal upload response", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusOK)
	w.Write(respData)
}

func handleUpdateFileReference(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()
	fileId := r.PathValue("fileid")
	if fileId == "" {
		http.Error(w, "Missing file ID", http.StatusBadRequest)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusInternalServerError)
		return
	}

	var req files.UpdateFileReferenceRequestProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf payload", http.StatusBadRequest)
		return
	}

	filesClient, err := files.CreateFilesClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create files client", "error", err)
		http.Error(w, "Failed to access files catalog", http.StatusInternalServerError)
		return
	}

	ref := &files.FileReferenceProto{
		Type: req.Type,
		Id:   req.Id,
	}

	if err := filesClient.SetReference(ctx, fileId, ref, []byte(userid)); err != nil {
		if err == files.ErrFileNotFound {
			http.Error(w, "File not found", http.StatusNotFound)
			return
		}
		slog.Error("Failed to update file reference", "error", err)
		http.Error(w, "Failed to update reference", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleGetFileDownloadLink(w http.ResponseWriter, r *http.Request) {
	permitted, compid, _ := hasCompanyReadPermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()
	fileId := r.PathValue("fileid")
	if fileId == "" {
		http.Error(w, "Missing file ID", http.StatusBadRequest)
		return
	}

	storageClient, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to initialize storage client", "error", err)
		http.Error(w, "Storage unavailable", http.StatusInternalServerError)
		return
	}

	rawObjectName := companies.FileRawObjectName(compid, fileId)
	downloadUrl, err := storageClient.GetObjectLink(ctx, storage.BucketName, rawObjectName, 60, "")
	if err != nil {
		slog.Error("Failed to generate download link", "error", err, "object", rawObjectName)
		http.Error(w, "Failed to get download link", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"url": downloadUrl})
}

func handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	permitted, compid, _ := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()
	fileId := r.PathValue("fileid")
	if fileId == "" {
		http.Error(w, "Missing file ID", http.StatusBadRequest)
		return
	}

	filesClient, err := files.CreateFilesClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create files client", "error", err)
		http.Error(w, "Failed to access files catalog", http.StatusInternalServerError)
		return
	}

	_, err = filesClient.RemoveFile(ctx, fileId)
	if err != nil {
		if err == files.ErrFileNotFound {
			http.Error(w, "File not found", http.StatusNotFound)
			return
		}
		slog.Error("Failed to remove file from catalog", "error", err)
		http.Error(w, "Failed to remove file", http.StatusInternalServerError)
		return
	}

	storageClient, err := storage.NewStorageClient()
	if err == nil {
		rawObjectName := companies.FileRawObjectName(compid, fileId)
		_ = storageClient.DeleteObject(ctx, storage.BucketName, rawObjectName)
	}

	w.WriteHeader(http.StatusOK)
}
