package companies

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"bokforing/accounting"
	"bokforing/audit"
	"bokforing/banking"
	"bokforing/common"
	"bokforing/files"
	"github.com/google/uuid"
	"github.com/tingdahl/goutils/storage"

	"google.golang.org/protobuf/proto"
)

// ImportCompanyDataPayload represents the structured payload containing protobuf files and attachment keys.
type ImportCompanyDataPayload struct {
	CompanyData      string   `json:"company_data"`
	AccountingData   string   `json:"accounting_data"`
	BankingData      string   `json:"banking_data"`
	FilesCatalogData string   `json:"files_catalog_data"`
	FileKeys         []string `json:"file_keys"`
}

// ImportCompanyResult holds the newly generated company ID and pre-signed upload URLs.
type ImportCompanyResult struct {
	ID               int64             `json:"id"`
	SignedUploadURLs map[string]string `json:"signed_upload_urls"`
}

// ImportCompanyData processes imported protobufs, creates a new unique company ID, writes objects to storage,
// generates pre-signed upload URLs for all requested file_keys, and records an audit log.
func ImportCompanyData(ctx context.Context, payload ImportCompanyDataPayload) (*ImportCompanyResult, error) {
	sc := getStorageClient()

	if payload.CompanyData == "" {
		return nil, errors.New("company_data is required")
	}

	companyRawBytes, err := base64.StdEncoding.DecodeString(payload.CompanyData)
	if err != nil {
		return nil, fmt.Errorf("invalid base64 in company_data: %w", err)
	}

	companyProtoBytes, err := storage.DecompressZstd(companyRawBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to decompress company protobuf: %w", err)
	}

	var companyRow CompanyProtoRow
	if err := proto.Unmarshal(companyProtoBytes, &companyRow); err != nil {
		return nil, fmt.Errorf("failed to unmarshal company protobuf: %w", err)
	}

	newID, err := GenerateRandomCompanyID()
	if err != nil {
		return nil, fmt.Errorf("failed to generate unique company ID: %w", err)
	}
	newIDStr := strconv.FormatInt(newID, 10)

	// Update company row with newly allocated ID and active status
	companyRow.Id = newID
	if companyRow.Uuid == "" {
		companyRow.Uuid = uuid.NewString()
	}
	companyRow.Status = CompanyProtoRow_COMPANY_STATUS_ACTIVE
	companyRow.DeleteOnDateid = 0
	companyRow.UpdatedAtUnixMs = time.Now().UnixMilli()
	if companyRow.CreatedAtUnixMs == 0 {
		companyRow.CreatedAtUnixMs = time.Now().UnixMilli()
	}

	updatedCompanyBytes, err := proto.Marshal(&companyRow)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal updated company: %w", err)
	}

	// Write company.v1.pb.zst
	companyKey := companyObjectName(newID)
	if _, err := sc.WriteObject(ctx, companyKey, updatedCompanyBytes); err != nil {
		return nil, fmt.Errorf("failed to write imported company object: %w", err)
	}

	// Write accounting.v1.pb.zst / .pb if provided
	if payload.AccountingData != "" {
		accBytes, err := base64.StdEncoding.DecodeString(payload.AccountingData)
		if err == nil && len(accBytes) > 0 {
			accKey := accounting.AccountingObjectName(newIDStr)
			if _, err := sc.WriteRawObject(ctx, accKey, accBytes); err != nil {
				slog.ErrorContext(ctx, "Failed to write imported accounting object", "error", err, "companyId", newIDStr)
			}
		}
	}

	// Write banking.v1.pb.zst / .pb if provided
	if payload.BankingData != "" {
		bankingBytes, err := base64.StdEncoding.DecodeString(payload.BankingData)
		if err == nil && len(bankingBytes) > 0 {
			bankingKey := banking.BankingCatalogObjectName(newIDStr)
			if _, err := sc.WriteRawObject(ctx, bankingKey, bankingBytes); err != nil {
				slog.ErrorContext(ctx, "Failed to write imported banking object", "error", err, "companyId", newIDStr)
			}
		}
	}

	// Write files.v1.pb.zst / .pb if provided
	if payload.FilesCatalogData != "" {
		filesBytes, err := base64.StdEncoding.DecodeString(payload.FilesCatalogData)
		if err == nil && len(filesBytes) > 0 {
			filesKey := files.CompanyFilesCatalogObjectName(newIDStr)
			if _, err := sc.WriteRawObject(ctx, filesKey, filesBytes); err != nil {
				slog.ErrorContext(ctx, "Failed to write imported files catalog object", "error", err, "companyId", newIDStr)
			}
		}
	}

	// Generate pre-signed PUT URLs for file attachments and audit logs
	signedUrls := make(map[string]string)
	for _, key := range payload.FileKeys {
		cleanKey := strings.TrimPrefix(strings.TrimSpace(key), "/")
		if strings.Contains(cleanKey, "..") || (!strings.HasPrefix(cleanKey, "files/") && !strings.HasPrefix(cleanKey, "audit/")) {
			continue // skip unsafe or unrelated keys
		}
		fullKey := common.CompanyPathPrefix(newIDStr) + "/" + cleanKey
		contentType := storage.ContentTypeFromKey(cleanKey)
		link, err := sc.GetUploadLink(ctx, fullKey, 3600, contentType)
		if err == nil && link != "" {
			signedUrls[key] = link
		}
	}

	_ = audit.Log(ctx, newIDStr, audit.AuditEntry{
		Module:       audit.ModuleCompany,
		Action:       "COMPANY_IMPORT",
		HumanSummary: fmt.Sprintf("Importerade företag '%s' (Org: %s) från säkerhetskopia", companyRow.Name, companyRow.LegalId),
		TechnicalDetails: map[string]string{
			"name":        companyRow.Name,
			"legal_id":    companyRow.LegalId,
			"files_count": strconv.Itoa(len(payload.FileKeys)),
		},
	})

	return &ImportCompanyResult{
		ID:               newID,
		SignedUploadURLs: signedUrls,
	}, nil
}
