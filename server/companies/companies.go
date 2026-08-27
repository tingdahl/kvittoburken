package companies

import (
	"context"
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"bokforing/accounting"
	"bokforing/audit"
	"bokforing/docstore"
	"bokforing/files"
	"bokforing/i18n"
	"bokforing/storage"

	"google.golang.org/protobuf/proto"
)

var (
	storageClient storage.StorageClient
	bucketName    string
	clientOnce    sync.Once
)

const companiesPrefix = "companies"

func companyObjectName(companyId int64) string {
	return fmt.Sprintf("%s/%d/company.pb", companiesPrefix, companyId)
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
	proto.Reset(&c.Data)
	if data == nil {
		return nil
	}
	if err := proto.Unmarshal(data, &c.Data); err != nil {
		return err
	}
	c.Data.ProtoReflect().SetUnknown(nil)
	return nil
}

// GetCurrency returns the company currency code (defaults to "SEK" if unset).
func (c *Company) GetCurrency() string {
	if c.Data.Currency != "" {
		return c.Data.Currency
	}
	return "SEK"
}

// GetCompany returns a Company instance for the given integer ID.
func GetCompany(id int64) *Company {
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

// GetCompanyByString returns a Company instance by parsing the decimal string ID.
func GetCompanyByString(idStr string) *Company {
	id, _ := strconv.ParseInt(idStr, 10, 64)
	return GetCompany(id)
}

// generateRandomCompanyID generates a cryptographically secure random positive int64 within JavaScript MAX_SAFE_INTEGER.
func generateRandomCompanyID() (int64, error) {
	var b [8]byte
	if _, err := crand.Read(b[:]); err != nil {
		return 0, err
	}
	// Mask to 50 bits (max ~1,125,899,906,842,623, well within JS Number.MAX_SAFE_INTEGER = 9,007,199,254,740,991)
	val := int64(binary.BigEndian.Uint64(b[:]) & 0x0003ffffffffffff)
	if val < 100000 {
		val += 100000
	}
	return val, nil
}

// CreateCompany creates a new company in storage with a random positive int64 ID, retrying on collision.
func CreateCompany(ctx context.Context, name string, legalId string, companyType CompanyProtoRow_CompanyType) (int64, error) {
	for attempt := 0; attempt < 20; attempt++ {
		newID, err := generateRandomCompanyID()
		if err != nil {
			return 0, err
		}

		data := &CompanyProtoRow{
			Id:              newID,
			Name:            name,
			LegalId:         legalId,
			CompanyType:     companyType,
			Currency:        "SEK",
			CreatedAtUnixMs: time.Now().UnixMilli(),
			UpdatedAtUnixMs: time.Now().UnixMilli(),
		}

		marshaled, err := proto.Marshal(data)
		if err != nil {
			return 0, err
		}

		companyFileName := companyObjectName(newID)

		_, err = storageClient.WriteObjectIfRevisionMatch(ctx, bucketName, companyFileName, marshaled, "")
		if err == nil {
			_ = audit.Log(ctx, strconv.FormatInt(newID, 10), audit.AuditEntry{
				Module:       audit.ModuleCompany,
				Action:       "COMPANY_CREATE",
				HumanSummary: i18n.T(i18n.MsgAuditCompanyCreate, name, legalId),
				TechnicalDetails: map[string]string{
					"legal_id": legalId,
					"type":     companyType.String(),
				},
			})
			return newID, nil
		}
		// On revision conflict or collision, loop with another random int64
	}

	return 0, errors.New("failed to allocate a unique company ID after multiple attempts")
}

func SoftDeleteCompany(ctx context.Context, id int64) error {
	comp := GetCompany(id)
	err := comp.Update(ctx, func(msg proto.Message) error {
		data := msg.(*CompanyProtoRow)
		data.DeletedAtUnixMs = time.Now().UnixMilli()
		return nil
	})
	if err != nil {
		return err
	}

	_ = audit.Log(ctx, strconv.FormatInt(id, 10), audit.AuditEntry{
		Module:       audit.ModuleCompany,
		Action:       "COMPANY_DELETE",
		HumanSummary: i18n.T(i18n.MsgAuditCompanyDelete, id),
		TechnicalDetails: map[string]string{
			"deleted_company_id": strconv.FormatInt(id, 10),
		},
	})

	return nil
}

// DeleteCompany deletes a company and all its related data (accounting, files, raw uploads) from the storage bucket.
func DeleteCompany(ctx context.Context, id int64) error {
	idStr := strconv.FormatInt(id, 10)
	// 1. Delete all raw files and documents under companies/{id}/ prefix
	companyPrefix := fmt.Sprintf("%s/%s/", companiesPrefix, idStr)
	objects, err := storageClient.ListObjects(ctx, bucketName, companyPrefix)
	if err == nil {
		for _, obj := range objects {
			_ = storageClient.DeleteObject(ctx, bucketName, obj.Key)
		}
	}

	// 2. Explicitly ensure primary objects are deleted
	_ = storageClient.DeleteObject(ctx, bucketName, companyObjectName(id))
	_ = storageClient.DeleteObject(ctx, bucketName, accounting.AccountingObjectName(idStr))
	_ = storageClient.DeleteObject(ctx, bucketName, files.FilesCatalogObjectName(idStr))
	return nil
}

// ListCompanies discovers all companies in the storage bucket.
func ListCompanies(ctx context.Context, includeSoftDeleted bool) ([]*CompanyProtoRow, error) {
	prefixes, err := storageClient.ListPrefixes(ctx, bucketName, companiesPrefix+"/", "/")
	if err != nil {
		return nil, err
	}

	var result []*CompanyProtoRow
	for _, p := range prefixes {
		idStr := strings.TrimPrefix(p, companiesPrefix+"/")
		idStr = strings.TrimSuffix(idStr, "/")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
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
func UpdateCompany(ctx context.Context, id int64, name, legalId, vatId string) error {
	comp := GetCompany(id)
	err := comp.Update(ctx, func(msg proto.Message) error {
		data := msg.(*CompanyProtoRow)
		data.Name = name
		data.LegalId = legalId
		data.VatId = vatId
		data.UpdatedAtUnixMs = time.Now().UnixMilli()
		return nil
	})
	if err != nil {
		return err
	}

	_ = audit.Log(ctx, strconv.FormatInt(id, 10), audit.AuditEntry{
		Module:       audit.ModuleCompany,
		Action:       "COMPANY_UPDATE",
		HumanSummary: i18n.T(i18n.MsgAuditCompanyUpdate, name, legalId),
		TechnicalDetails: map[string]string{
			"name":     name,
			"legal_id": legalId,
			"vat_id":   vatId,
		},
	})

	return nil
}

// GetAccountingClient returns the AccountingClient for this company.
func (c *Company) GetAccountingClient(ctx context.Context) (*accounting.AccountingClient, error) {
	return accounting.GetAccountingClient(ctx, strconv.FormatInt(c.Data.Id, 10))
}

// GetFilesClient returns the FilesClient for this company.
func (c *Company) GetFilesClient(ctx context.Context) (*files.FilesClient, error) {
	return files.GetFilesClient(ctx, strconv.FormatInt(c.Data.Id, 10))
}

// SetStorageClientForTest overrides the storage client and bucket name for testing purposes.
func SetStorageClientForTest(client storage.StorageClient, bucket string) {
	storageClient = client
	bucketName = bucket
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return client, nil
	})
	storage.BucketName = bucket
}

// RunMaintenance performs maintenance tasks for companies, including per-company accounting and files maintenance.
func RunMaintenance(ctx context.Context) error {
	companyList, err := ListCompanies(ctx, true)
	if err != nil {
		return fmt.Errorf("failed to list companies for maintenance: %w", err)
	}

	for _, compRow := range companyList {
		if compRow.Id == 0 {
			continue
		}
		comp := GetCompany(compRow.Id)
		comp.Data.Reset()
		proto.Merge(&comp.Data, compRow)

		// 1. Accounting maintenance
		acc, err := comp.GetAccountingClient(ctx)
		if err != nil {
			slog.WarnContext(ctx, "Failed to create accounting client for company maintenance", "companyId", compRow.Id, "error", err)
		} else if err := acc.RunMaintenance(ctx); err != nil {
			slog.WarnContext(ctx, "Accounting maintenance error for company", "companyId", compRow.Id, "error", err)
		}

		// 2. Files maintenance (orphan scan and cleanup)
		fc, err := comp.GetFilesClient(ctx)
		if err != nil {
			slog.WarnContext(ctx, "Failed to create files client for company maintenance", "companyId", compRow.Id, "error", err)
		} else if _, err := fc.RunMaintenance(ctx, files.DefaultOrphanMinAge); err != nil {
			slog.WarnContext(ctx, "Files maintenance error for company", "companyId", compRow.Id, "error", err)
		}
	}
	return nil
}
