package companies

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"bokforing/docstore"
	"bokforing/storage"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

var (
	storageClient storage.StorageClient
	bucketName    string
	clientOnce    sync.Once
)

const companiesPrefix = "companies"

func companyObjectName(companyId string) string {
	return fmt.Sprintf("%s/%s/company.pb", companiesPrefix, companyId)
}

func AccountingObjectName(companyId string) string {
	return fmt.Sprintf("%s/%s/accounting.pb.br", companiesPrefix, companyId)
}

func FilesCatalogObjectName(companyId string) string {
	return fmt.Sprintf("%s/%s/files.pb.br", companiesPrefix, companyId)
}

func FileRawObjectName(companyId string, fileId string) string {
	return fmt.Sprintf("%s/%s/files/%s", companiesPrefix, companyId, fileId)
}

func FilesPrefix(companyId string) string {
	return fmt.Sprintf("%s/%s/files/", companiesPrefix, companyId)
}

func Init() {
	clientOnce.Do(func() {
		client, err := storage.NewStorageClient()
		if err != nil {
			slog.Error("Failed to create storage client for companies", "error", err)
		}
		storageClient = client
		bucketName = storage.BucketName
	})
}

// Company represents a single company instance managed via docstore
type Company struct {
	docstore.Document
	Data CompanyProtoRow
}

func (c *Company) ReadFromProto(data []byte) error {
	if err := proto.Unmarshal(data, &c.Data); err != nil {
		return err
	}
	c.Data.ProtoReflect().SetUnknown(nil)
	return nil
}

// GetCompany returns a Company instance for the given ID.
// It does not load the data from storage immediately; call UpdateFromStorage() if needed.
func GetCompany(id string) *Company {
	objectName := companyObjectName(id)
	comp := &Company{
		Document: docstore.Document{
			Storage:    storageClient,
			BucketName: bucketName,
			ObjectName: objectName,
		},
	}
	comp.Handler = comp
	comp.ProtoMsg = &comp.Data
	return comp
}

// CreateCompany creates a new company in storage and returns its UUID.
func CreateCompany(ctx context.Context, name string, legalId string, companyType CompanyProtoRow_CompanyType) (string, error) {
	newID := uuid.New().String()

	data := &CompanyProtoRow{
		Id:              newID,
		Name:            name,
		LegalId:         legalId,
		CompanyType:     companyType,
		CreatedAtUnixMs: time.Now().UnixMilli(),
		UpdatedAtUnixMs: time.Now().UnixMilli(),
	}

	marshaled, err := proto.Marshal(data)
	if err != nil {
		return "", err
	}

	companyFileName := companyObjectName(newID)

	_, err = storageClient.WriteObjectIfRevisionMatch(ctx, bucketName, companyFileName, marshaled, "")
	if err != nil {
		return "", err
	}

	return newID, nil
}

func SoftDeleteCompany(ctx context.Context, id string) error {
	comp := GetCompany(id)
	return comp.Update(ctx, func(msg proto.Message) error {
		data := msg.(*CompanyProtoRow)
		data.DeletedAtUnixMs = time.Now().UnixMilli()
		return nil
	})
}

// DeleteCompany deletes a company and all its related data (accounting, files, raw uploads) from the storage bucket.
func DeleteCompany(ctx context.Context, id string) error {
	// 1. Delete all raw files and documents under companies/{id}/ prefix
	companyPrefix := fmt.Sprintf("%s/%s/", companiesPrefix, id)
	objects, err := storageClient.ListObjects(ctx, bucketName, companyPrefix)
	if err == nil {
		for _, obj := range objects {
			_ = storageClient.DeleteObject(ctx, bucketName, obj.Key)
		}
	}

	// 2. Explicitly ensure primary objects are deleted
	_ = storageClient.DeleteObject(ctx, bucketName, companyObjectName(id))
	_ = storageClient.DeleteObject(ctx, bucketName, AccountingObjectName(id))
	_ = storageClient.DeleteObject(ctx, bucketName, FilesCatalogObjectName(id))
	return nil
}

// ListCompanies discovers all companies in the storage bucket.
func ListCompanies(ctx context.Context, includeSoftDeleted bool) ([]*CompanyProtoRow, error) {
	// List prefixes (directories) in the bucket under 'companies/'
	prefixes, err := storageClient.ListPrefixes(ctx, bucketName, companiesPrefix+"/", "/")
	if err != nil {
		return nil, err
	}

	var result []*CompanyProtoRow
	for _, p := range prefixes {
		id := strings.TrimPrefix(p, companiesPrefix+"/")
		id = strings.TrimSuffix(id, "/")
		// Simple validation: must be a UUID
		if _, err := uuid.Parse(id); err != nil {
			continue
		}

		comp := GetCompany(id)
		if err := comp.UpdateFromStorage(); err == nil {
			if !includeSoftDeleted && comp.Data.DeletedAtUnixMs != 0 {
				continue
			}
			result = append(result, &comp.Data)
		}
	}
	return result, nil
}

// UpdateCompany updates mutable fields of an existing company.
// Uses optimistic concurrency: retries on generation mismatch.
func UpdateCompany(ctx context.Context, id, name, legalId, vatId string) error {
	comp := GetCompany(id)
	return comp.Update(ctx, func(msg proto.Message) error {
		data := msg.(*CompanyProtoRow)
		data.Name = name
		data.LegalId = legalId
		data.VatId = vatId
		data.UpdatedAtUnixMs = time.Now().UnixMilli()
		return nil
	})
}

// SetStorageClientForTest overrides the storage client and bucket name for testing purposes.
func SetStorageClientForTest(client storage.StorageClient, bucket string) {
	storageClient = client
	bucketName = bucket
}
