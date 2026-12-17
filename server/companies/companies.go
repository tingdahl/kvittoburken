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
	"bokforing/banking"
	"bokforing/common"
	"bokforing/files"
	"bokforing/i18n"
	"bokforing/siteadmin"
	"github.com/google/uuid"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/docstore"

	"google.golang.org/protobuf/proto"
)

var (
	storageMu     sync.RWMutex
	storageClient storage.StorageClient
)

const SchemaMinor int32 = 0

func companyObjectName(companyId int64) string {
	return fmt.Sprintf("%s/company.v1.pb.zst", common.CompanyPathPrefix(strconv.FormatInt(companyId, 10)))
}

// Init initializes or refreshes the package-level storage client used by companies helpers.
func Init() {
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for companies", "error", err)
		return
	}
	storageMu.Lock()
	storageClient = client
	storageMu.Unlock()
}

func getStorageClient() storage.StorageClient {
	storageMu.RLock()
	sc := storageClient
	storageMu.RUnlock()
	if sc == nil {
		Init()
		storageMu.RLock()
		sc = storageClient
		storageMu.RUnlock()
	}
	return sc
}

// CompanyClient represents a single company instance managed via docstore
type CompanyClient struct {
	docstore.Document
	Data CompanyProtoRow
}

func (c *CompanyClient) ReadFromProto(data []byte) error {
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

func (c *CompanyClient) GetSchemaMinorVersion() int32 {
	return c.Data.SchemaMinorVersion
}

func (c *CompanyClient) StampVersion(msg proto.Message, schemaMinor int32, commit string) {
	doc := msg.(*CompanyProtoRow)
	doc.SchemaMinorVersion = schemaMinor
	doc.LastModifiedByCommit = commit
}

func (c *CompanyClient) GetDocument() *docstore.Document {
	return &c.Document
}

// GetCurrency returns the company currency code (defaults to "SEK" if unset).
func (c *CompanyClient) GetCurrency() string {
	if c.Data.Currency != "" {
		return c.Data.Currency
	}
	return "SEK"
}

// IsWritable returns true if the company is in an active, non-migrating, non-deleted state.
func (c *CompanyClient) IsWritable() bool {
	return c.Data.Status == CompanyProtoRow_COMPANY_STATUS_ACTIVE && !c.IsDeleted()
}

// IsDeleted returns true if the company is marked for deletion (DeleteOnDateid > 0).
func (c *CompanyClient) IsDeleted() bool {
	return c.Data.DeleteOnDateid > 0
}

// IsMigrating returns true if the company is currently undergoing migration.
func (c *CompanyClient) IsMigrating() bool {
	return c.Data.Status == CompanyProtoRow_COMPANY_STATUS_MIGRATING
}

// IsLocked returns true if the company is locked for maintenance or administratively.
func (c *CompanyClient) IsLocked() bool {
	return c.Data.Status == CompanyProtoRow_COMPANY_STATUS_LOCKED
}

// CreateCompanyClient creates and initializes a CompanyClient by loading from storage.
func CreateCompanyClient(ctx context.Context, id int64) (*CompanyClient, error) {
	comp := GetCompanyClient(id)
	if err := comp.UpdateFromStorage(); err != nil {
		return nil, err
	}
	return comp, nil
}

// GetCompanyClient returns a CompanyClient instance for the given integer ID.
func GetCompanyClient(id int64) *CompanyClient {
	objectName := companyObjectName(id)
	comp := &CompanyClient{
		Document: docstore.Document{
			Storage:              getStorageClient(),
			ObjectName:           objectName,
			SupportedSchemaMinor: SchemaMinor,
		},
	}
	comp.Client = comp
	comp.ProtoMsg = &comp.Data
	return comp
}

// GetCompanyClientByString returns a CompanyClient instance by parsing the decimal string ID.
func GetCompanyClientByString(idStr string) *CompanyClient {
	id, _ := strconv.ParseInt(idStr, 10, 64)
	return GetCompanyClient(id)
}

// GetCompany alias for backwards compatibility.
func GetCompany(id int64) *CompanyClient {
	return GetCompanyClient(id)
}

// GetCompanyByString alias for backwards compatibility.
func GetCompanyByString(idStr string) *CompanyClient {
	return GetCompanyClientByString(idStr)
}

// GenerateRandomCompanyID generates a cryptographically secure random positive int64 within JavaScript MAX_SAFE_INTEGER,
// guaranteeing it will never collide with the reserved common.SiteAdminCompanyID.
func GenerateRandomCompanyID() (int64, error) {
	for {
		var b [8]byte
		if _, err := crand.Read(b[:]); err != nil {
			return 0, err
		}
		// Mask to 50 bits (max ~1,125,899,906,842,623, well within JS Number.MAX_SAFE_INTEGER = 9,007,199,254,740,991)
		val := int64(binary.BigEndian.Uint64(b[:]) & 0x0003ffffffffffff)
		if val < 100000 {
			val += 100000
		}
		if val != common.SiteAdminCompanyID {
			return val, nil
		}
	}
}

// CreateCompany creates a new company in storage with a random positive int64 ID, retrying on collision.
func CreateCompany(ctx context.Context, name string, legalId string, companyType CompanyProtoRow_CompanyType) (int64, error) {
	for attempt := 0; attempt < 20; attempt++ {
		newID, err := GenerateRandomCompanyID()
		if err != nil {
			return 0, err
		}

		data := &CompanyProtoRow{
			Id:              newID,
			Uuid:            uuid.NewString(),
			Name:            name,
			LegalId:         legalId,
			CompanyType:     companyType,
			Status:          CompanyProtoRow_COMPANY_STATUS_ACTIVE,
			Currency:        "SEK",
			CreatedAtUnixMs: time.Now().UnixMilli(),
			UpdatedAtUnixMs: time.Now().UnixMilli(),
		}

		marshaled, err := proto.Marshal(data)
		if err != nil {
			return 0, err
		}

		companyFileName := companyObjectName(newID)

		_, err = getStorageClient().WriteObjectIfRevisionMatch(ctx, companyFileName, marshaled, "")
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
	graceDays := int(siteadmin.GetSiteAdminClient().GetCompanyDeletionGraceDays())
	comp := GetCompanyClient(id)
	var deleteOnDateID int32
	err := comp.Update(ctx, func(msg proto.Message) error {
		data := msg.(*CompanyProtoRow)
		now := time.Now()

		softDeletedDate := common.GetDateNumberFromTime(now)
		baseDate := softDeletedDate

		adminSettings := siteadmin.GetSiteAdminClient().GetCompanyAdminSettings(id)
		if adminSettings != nil && adminSettings.PaidUntilDateid > 0 {
			if adminSettings.PaidUntilDateid < baseDate {
				baseDate = adminSettings.PaidUntilDateid
			}
		}

		data.DeleteOnDateid = common.AddDaysToDateNumber(baseDate, graceDays)
		deleteOnDateID = data.DeleteOnDateid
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
			"delete_on_dateid":   strconv.Itoa(int(deleteOnDateID)),
		},
	})

	return nil
}

func UndeleteCompany(ctx context.Context, id int64) error {
	comp := GetCompanyClient(id)
	err := comp.Update(ctx, func(msg proto.Message) error {
		data := msg.(*CompanyProtoRow)
		data.DeleteOnDateid = 0
		return nil
	})
	if err != nil {
		return err
	}

	_ = audit.Log(ctx, strconv.FormatInt(id, 10), audit.AuditEntry{
		Module:       audit.ModuleCompany,
		Action:       "COMPANY_UNDELETE",
		HumanSummary: i18n.T(i18n.MsgAuditCompanyUndelete, id),
		TechnicalDetails: map[string]string{
			"undeleted_company_id": strconv.FormatInt(id, 10),
		},
	})

	return nil
}

// DeleteCompany deletes a company and all its related data (accounting, files, raw uploads) from the storage bucket.
func DeleteCompany(ctx context.Context, id int64) error {
	idStr := strconv.FormatInt(id, 10)
	sc := getStorageClient()
	// 1. Delete all raw files and documents under companies/{id}/ prefix
	companyPrefix := common.CompanyPathPrefix(idStr) + "/"
	objects, err := sc.ListObjects(ctx, companyPrefix)
	if err == nil {
		for _, obj := range objects {
			_ = sc.DeleteObject(ctx, obj.Key)
		}
	}

	// 2. Explicitly ensure primary objects are deleted
	_ = sc.DeleteObject(ctx, companyObjectName(id))
	_ = sc.DeleteObject(ctx, accounting.AccountingObjectName(idStr))
	_ = sc.DeleteObject(ctx, files.CompanyFilesCatalogObjectName(idStr))
	_ = sc.DeleteObject(ctx, banking.BankingCatalogObjectName(idStr))
	return nil
}

// ListCompanies discovers all companies in the storage bucket.
func ListCompanies(ctx context.Context, includeSoftDeleted bool) ([]*CompanyProtoRow, error) {
	prefixes, err := getStorageClient().ListPrefixes(ctx, common.CompaniesPathPrefix+"/", "/")
	if err != nil {
		return nil, err
	}

	var result []*CompanyProtoRow
	for _, p := range prefixes {
		idStr := strings.TrimPrefix(p, common.CompaniesPathPrefix+"/")
		idStr = strings.TrimSuffix(idStr, "/")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			continue
		}

		comp := GetCompanyClient(id)
		if err := comp.UpdateFromStorage(); err == nil {
			if !includeSoftDeleted && comp.Data.DeleteOnDateid != 0 {
				continue
			}
			result = append(result, &comp.Data)
		}
	}
	return result, nil
}

// UpdateCompany updates mutable fields of an existing company and reports whether companyType changed.
// Uses optimistic concurrency: retries on generation mismatch.
func UpdateCompany(ctx context.Context, id int64, name, legalId, vatId string, companyType CompanyProtoRow_CompanyType) (bool, error) {
	comp := GetCompanyClient(id)
	typeChanged := false
	err := comp.Update(ctx, func(msg proto.Message) error {
		data := msg.(*CompanyProtoRow)
		typeChanged = data.CompanyType != companyType
		data.Name = name
		data.LegalId = legalId
		data.VatId = vatId
		data.CompanyType = companyType
		data.UpdatedAtUnixMs = time.Now().UnixMilli()
		return nil
	})
	if err != nil {
		return false, err
	}

	_ = audit.Log(ctx, strconv.FormatInt(id, 10), audit.AuditEntry{
		Module:       audit.ModuleCompany,
		Action:       "COMPANY_UPDATE",
		HumanSummary: i18n.T(i18n.MsgAuditCompanyUpdate, name, legalId),
		TechnicalDetails: map[string]string{
			"name":         name,
			"legal_id":     legalId,
			"vat_id":       vatId,
			"company_type": companyType.String(),
		},
	})

	return typeChanged, nil
}

// GetAccountingClient returns the AccountingClient for this company.
func (c *CompanyClient) GetAccountingClient(ctx context.Context) (*accounting.AccountingClient, error) {
	return accounting.GetAccountingClient(ctx, strconv.FormatInt(c.Data.Id, 10))
}

// GetFilesClient returns the FilesClient for this company.
func (c *CompanyClient) GetFilesClient(ctx context.Context) (*files.FilesClient, error) {
	return files.GetFilesClient(ctx, strconv.FormatInt(c.Data.Id, 10))
}

// GetBankingClient returns the BankingClient for this company.
func (c *CompanyClient) GetBankingClient(ctx context.Context) (*banking.BankingClient, error) {
	return banking.GetBankingClient(ctx, strconv.FormatInt(c.Data.Id, 10))
}

// SetStorageClientForTest overrides the storage client for testing purposes.
func SetStorageClientForTest(client storage.StorageClient) {
	storageMu.Lock()
	storageClient = client
	storageMu.Unlock()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return client, nil
	})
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
		comp := GetCompanyClient(compRow.Id)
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
