package siteadmin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"bokforing/audit"
	"bokforing/common"
	"bokforing/docstore"
	"bokforing/files"
	"bokforing/storage"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

const (
	SchemaMinor    int32  = 0
	ReceiptsPrefix string = "siteadmin/receipts"
	DbObjectName   string = "siteadmin.v1.pb"
)

var (
	ErrCompanyNotFound = errors.New("company admin settings not found")
	ErrReceiptNotFound = errors.New("payment receipt not found")
	ErrInvalidGraceDays = errors.New("company deletion grace days cannot be negative")
	ErrNilSettings      = errors.New("settings cannot be nil")
	ErrNilReceipt       = errors.New("receipt cannot be nil")
	initOnce           sync.Once
	siteAdmin          SiteAdminClient
)

type SiteAdminClient struct {
	docstore.Document
	data SiteAdminProto
}

func (s *SiteAdminClient) ReadFromProto(data []byte) error {
	proto.Reset(&s.data)
	if data == nil {
		return nil
	}
	return proto.Unmarshal(data, &s.data)
}

func (s *SiteAdminClient) GetSchemaMinorVersion() int32 {
	return s.data.SchemaMinorVersion
}

func (s *SiteAdminClient) StampVersion(msg proto.Message, schemaMinor int32, commit string) {
	doc := msg.(*SiteAdminProto)
	doc.SchemaMinorVersion = schemaMinor
	doc.LastModifiedByCommit = commit
}

// Init initializes the global SiteAdminClient.
func Init() {
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for siteadmin", "error", err)
		return
	}
	siteAdmin.Storage = client
	siteAdmin.BucketName = storage.BucketName
	siteAdmin.ObjectName = DbObjectName
	siteAdmin.Client = &siteAdmin
	siteAdmin.SupportedSchemaMinor = SchemaMinor
	siteAdmin.ProtoMsg = &siteAdmin.data
	_ = siteAdmin.UpdateFromStorage()
}

// SetStorageClientForTest sets the storage client for test environments.
func SetStorageClientForTest(client storage.StorageClient, bucket string) {
	siteAdmin.Storage = client
	siteAdmin.BucketName = bucket
	siteAdmin.ObjectName = DbObjectName
	siteAdmin.Client = &siteAdmin
	siteAdmin.SupportedSchemaMinor = SchemaMinor
	siteAdmin.ProtoMsg = &siteAdmin.data
	_ = siteAdmin.UpdateFromStorage()
}

func init() {
	Init()
}

// GetSiteAdminClient returns the global SiteAdminClient instance.
func GetSiteAdminClient() *SiteAdminClient {
	return &siteAdmin
}

// CreateSiteAdminClient returns the initialized SiteAdminClient after updating from storage.
func CreateSiteAdminClient(ctx context.Context) (*SiteAdminClient, error) {
	if err := siteAdmin.UpdateFromStorage(); err != nil {
		return nil, err
	}
	return &siteAdmin, nil
}

const DefaultCompanyDeletionGraceDays int32 = 30

// GetGlobalSettings retrieves a copy of global siteadmin settings.
func (s *SiteAdminClient) GetGlobalSettings() *SiteAdminSettingsProto {
	s.Rwlock.RLock()
	defer s.Rwlock.RUnlock()

	if s.data.Settings != nil {
		return proto.Clone(s.data.Settings).(*SiteAdminSettingsProto)
	}
	return &SiteAdminSettingsProto{
		CompanyDeletionGraceDays: DefaultCompanyDeletionGraceDays,
	}
}

// GetCompanyDeletionGraceDays returns the configured deletion grace period in days.
func (s *SiteAdminClient) GetCompanyDeletionGraceDays() int32 {
	s.Rwlock.RLock()
	defer s.Rwlock.RUnlock()

	if s.data.Settings != nil && s.data.Settings.CompanyDeletionGraceDays > 0 {
		return s.data.Settings.CompanyDeletionGraceDays
	}
	return DefaultCompanyDeletionGraceDays
}

// SetGlobalSettings updates the global siteadmin settings and writes an audit log.
func (s *SiteAdminClient) SetGlobalSettings(ctx context.Context, settings *SiteAdminSettingsProto, userId string) (*SiteAdminSettingsProto, error) {
	if settings == nil {
		return nil, ErrNilSettings
	}
	if settings.CompanyDeletionGraceDays < 0 {
		return nil, ErrInvalidGraceDays
	}

	err := s.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*SiteAdminProto)
		doc.Settings = proto.Clone(settings).(*SiteAdminSettingsProto)
		return nil
	})
	if err != nil {
		return nil, err
	}

	_ = audit.Log(ctx, strconv.FormatInt(common.SiteAdminCompanyID, 10), audit.AuditEntry{
		Module: audit.ModuleSiteAdmin,
		Action: "SITEADMIN_SETTINGS_UPDATED",
		UserID: userId,
		TechnicalDetails: map[string]string{
			"companyDeletionGraceDays": strconv.FormatInt(int64(settings.CompanyDeletionGraceDays), 10),
		},
	})

	return s.GetGlobalSettings(), nil
}

// SetCompanyDeletionGraceDays sets the company deletion grace days setting and writes an audit log.
func (s *SiteAdminClient) SetCompanyDeletionGraceDays(ctx context.Context, days int32, userId string) (*SiteAdminSettingsProto, error) {
	if days < 0 {
		return nil, ErrInvalidGraceDays
	}

	err := s.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*SiteAdminProto)
		if doc.Settings == nil {
			doc.Settings = &SiteAdminSettingsProto{}
		}
		doc.Settings.CompanyDeletionGraceDays = days
		return nil
	})
	if err != nil {
		return nil, err
	}

	_ = audit.Log(ctx, strconv.FormatInt(common.SiteAdminCompanyID, 10), audit.AuditEntry{
		Module: audit.ModuleSiteAdmin,
		Action: "SITEADMIN_SETTINGS_UPDATED",
		UserID: userId,
		TechnicalDetails: map[string]string{
			"companyDeletionGraceDays": strconv.FormatInt(int64(days), 10),
		},
	})

	return s.GetGlobalSettings(), nil
}

// GetCompanyAdminSettings retrieves a copy of company admin settings for a given company ID.
func (s *SiteAdminClient) GetCompanyAdminSettings(companyID int64) *CompanyAdminSettingsProto {
	s.Rwlock.RLock()
	defer s.Rwlock.RUnlock()

	if s.data.Companies != nil {
		if setting, ok := s.data.Companies[companyID]; ok && setting != nil {
			return proto.Clone(setting).(*CompanyAdminSettingsProto)
		}
	}

	return &CompanyAdminSettingsProto{
		CompanyId:       companyID,
		PaidUntilDateid: 0,
	}
}

// GetAllCompanySettings retrieves copies of all company admin settings.
func (s *SiteAdminClient) GetAllCompanySettings() map[int64]*CompanyAdminSettingsProto {
	s.Rwlock.RLock()
	defer s.Rwlock.RUnlock()

	result := make(map[int64]*CompanyAdminSettingsProto, len(s.data.Companies))
	for compID, setting := range s.data.Companies {
		if setting != nil {
			result[compID] = proto.Clone(setting).(*CompanyAdminSettingsProto)
		}
	}
	return result
}

// SetPaidUntil updates the paid_until_dateid for a company, emits an audit log, and returns the updated settings.
func (s *SiteAdminClient) SetPaidUntil(ctx context.Context, companyID int64, paidUntilDateID int32, userId string) (*CompanyAdminSettingsProto, error) {
	err := s.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*SiteAdminProto)
		if doc.Companies == nil {
			doc.Companies = make(map[int64]*CompanyAdminSettingsProto)
		}

		setting, exists := doc.Companies[companyID]
		now := time.Now().UnixMilli()
		if !exists || setting == nil {
			setting = &CompanyAdminSettingsProto{
				CompanyId:        companyID,
				PaidUntilDateid:  paidUntilDateID,
				UpdatedAtUnixMs:  now,
			}
			doc.Companies[companyID] = setting
			return nil
		}

		setting.PaidUntilDateid = paidUntilDateID
		setting.UpdatedAtUnixMs = now
		return nil
	})
	if err != nil {
		return nil, err
	}

	_ = audit.Log(ctx, strconv.FormatInt(companyID, 10), audit.AuditEntry{
		Module: audit.ModuleCompany,
		Action: "COMPANY_PAID_UNTIL_UPDATED",
		UserID: userId,
		TechnicalDetails: map[string]string{
			"paidUntilDateId": strconv.FormatInt(int64(paidUntilDateID), 10),
		},
	})

	return s.GetCompanyAdminSettings(companyID), nil
}

// AddReceipt adds a payment receipt record for a company, saves its PDF to the receipts file catalog, emits an audit log, and returns the saved receipt.
func (s *SiteAdminClient) AddReceipt(ctx context.Context, companyID int64, req *AddReceiptRequestProto, userId string) (*PaymentReceiptProto, error) {
	if req == nil || req.Receipt == nil {
		return nil, ErrNilReceipt
	}

	receipt := proto.Clone(req.Receipt).(*PaymentReceiptProto)
	if receipt.Id == "" {
		receipt.Id = uuid.New().String()
	}
	if receipt.CreatedAtUnixMs <= 0 {
		receipt.CreatedAtUnixMs = time.Now().UnixMilli()
	}

	// 1. If PDF bytes are provided, store via generalized FilesClient under ReceiptsPrefix
	if len(req.PdfContent) > 0 {
		fc, err := files.GetFilesClientForPrefix(ctx, ReceiptsPrefix)
		if err != nil {
			return nil, fmt.Errorf("failed to get receipts files client: %w", err)
		}

		filename := req.PdfFilename
		if filename == "" {
			filename = fmt.Sprintf("receipt-%s.pdf", receipt.Id)
		}

		meta, err := fc.AddFile(ctx, &files.FileMetadataProto{
			Name:      filename,
			SizeBytes: int64(len(req.PdfContent)),
		}, []byte(userId))
		if err != nil {
			return nil, fmt.Errorf("failed to record receipt file metadata: %w", err)
		}

		err = fc.WriteFileContent(ctx, meta.FileId, req.PdfContent)
		if err != nil {
			return nil, fmt.Errorf("failed to write receipt file content: %w", err)
		}

		receipt.ReceiptFileId = meta.FileId
	}

	// 2. Append receipt to siteadmin database
	err := s.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*SiteAdminProto)
		if doc.Companies == nil {
			doc.Companies = make(map[int64]*CompanyAdminSettingsProto)
		}

		now := time.Now().UnixMilli()
		setting, exists := doc.Companies[companyID]
		if !exists || setting == nil {
			setting = &CompanyAdminSettingsProto{
				CompanyId:        companyID,
				PaidUntilDateid:  receipt.ExtendedUntilDateid,
				UpdatedAtUnixMs:  now,
				Receipts:         []*PaymentReceiptProto{receipt},
			}
			doc.Companies[companyID] = setting
			return nil
		}

		if receipt.ExtendedUntilDateid > setting.PaidUntilDateid {
			setting.PaidUntilDateid = receipt.ExtendedUntilDateid
		}
		setting.UpdatedAtUnixMs = now
		setting.Receipts = append(setting.Receipts, receipt)
		return nil
	})
	if err != nil {
		return nil, err
	}

	_ = audit.Log(ctx, strconv.FormatInt(companyID, 10), audit.AuditEntry{
		Module: audit.ModuleCompany,
		Action: "COMPANY_RECEIPT_ADDED",
		UserID: userId,
		TechnicalDetails: map[string]string{
			"receiptId": receipt.Id,
			"invoiceId": receipt.InvoiceId,
		},
	})

	return receipt, nil
}

// GetReceipt returns a receipt by ID or InvoiceId for a company.
func (s *SiteAdminClient) GetReceipt(companyID int64, receiptID string) *PaymentReceiptProto {
	setting := s.GetCompanyAdminSettings(companyID)
	for _, r := range setting.Receipts {
		if r.Id == receiptID || r.InvoiceId == receiptID {
			return r
		}
	}
	return nil
}

// ReceiptRawObjectName returns the object storage key for a receipt file.
func ReceiptRawObjectName(receiptFileID int32) string {
	return files.FileRawObjectName(ReceiptsPrefix, receiptFileID)
}

// GetReceiptPDF retrieves the raw PDF bytes and metadata for a specific receipt of a company.
func (s *SiteAdminClient) GetReceiptPDF(ctx context.Context, companyID int64, receiptID string) ([]byte, *files.FileMetadataProto, error) {
	setting := s.GetCompanyAdminSettings(companyID)
	var matchedReceipt *PaymentReceiptProto
	for _, r := range setting.Receipts {
		if r.Id == receiptID || r.InvoiceId == receiptID {
			matchedReceipt = r
			break
		}
	}

	if matchedReceipt == nil {
		return nil, nil, ErrReceiptNotFound
	}

	if matchedReceipt.ReceiptFileId <= 0 {
		return nil, nil, errors.New("no PDF file attached to this receipt")
	}

	fc, err := files.GetFilesClientForPrefix(ctx, ReceiptsPrefix)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get receipts files client: %w", err)
	}

	meta := fc.GetFile(matchedReceipt.ReceiptFileId)
	if meta == nil {
		return nil, nil, files.ErrFileNotFound
	}

	content, err := fc.ReadFileContent(ctx, matchedReceipt.ReceiptFileId)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read receipt file content: %w", err)
	}

	return content, meta, nil
}

// GetReceiptDownloadLink returns a pre-signed storage URL and file metadata for a specific receipt.
func (s *SiteAdminClient) GetReceiptDownloadLink(ctx context.Context, companyID int64, receiptID string, validitySeconds int) (string, *files.FileMetadataProto, error) {
	setting := s.GetCompanyAdminSettings(companyID)
	var matchedReceipt *PaymentReceiptProto
	for _, r := range setting.Receipts {
		if r.Id == receiptID || r.InvoiceId == receiptID {
			matchedReceipt = r
			break
		}
	}

	if matchedReceipt == nil {
		return "", nil, ErrReceiptNotFound
	}

	if matchedReceipt.ReceiptFileId <= 0 {
		return "", nil, errors.New("no PDF file attached to this receipt")
	}

	fc, err := files.GetFilesClientForPrefix(ctx, ReceiptsPrefix)
	if err != nil {
		return "", nil, fmt.Errorf("failed to get receipts files client: %w", err)
	}

	meta := fc.GetFile(matchedReceipt.ReceiptFileId)
	if meta == nil {
		return "", nil, files.ErrFileNotFound
	}

	storageClient, err := storage.NewStorageClient()
	if err != nil {
		return "", nil, fmt.Errorf("failed to initialize storage client: %w", err)
	}

	rawObjectName := fc.RawObjectName(matchedReceipt.ReceiptFileId)
	url, err := storageClient.GetObjectLink(ctx, storage.BucketName, rawObjectName, validitySeconds, "")
	if err != nil {
		return "", nil, fmt.Errorf("failed to generate signed download link: %w", err)
	}

	return url, meta, nil
}

