package companies

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"bokforing/protodb"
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

func TransactionsObjectName(companyId string) string {
	return fmt.Sprintf("%s/%s/transactions.pb", companiesPrefix, companyId)
}

func AccountsObjectName(companyId string) string {
	return fmt.Sprintf("%s/%s/accounts.pb", companiesPrefix, companyId)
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

// Company represents a single company instance managed via protodb
type Company struct {
	protodb.DBBase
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
		DBBase: protodb.DBBase{
			Storage:    storageClient,
			BucketName: bucketName,
			ObjectName: objectName,
		},
	}
	comp.Handler = comp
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

	_, err = storageClient.WriteObjectIfGenerationMatch(ctx, bucketName, companyObjectName(newID), marshaled, 0)
	if err != nil {
		return "", err
	}

	return newID, nil
}

// ListCompanies discovers all companies in the storage bucket.
func ListCompanies(ctx context.Context) ([]*CompanyProtoRow, error) {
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
			result = append(result, &comp.Data)
		}
	}
	return result, nil
}

// UpdateCompany updates mutable fields of an existing company.
// Uses optimistic concurrency: retries on generation mismatch.
func UpdateCompany(ctx context.Context, id, name, legalId, vatId string) error {
	for i := 0; i < 100; i++ {
		comp := GetCompany(id)
		if err := comp.UpdateFromStorage(); err != nil {
			return fmt.Errorf("company not found: %w", err)
		}

		comp.Data.Name = name
		comp.Data.LegalId = legalId
		comp.Data.VatId = vatId
		comp.Data.UpdatedAtUnixMs = time.Now().UnixMilli()

		marshaled, err := proto.Marshal(&comp.Data)
		if err != nil {
			return err
		}

		_, err = storageClient.WriteObjectIfGenerationMatch(ctx, bucketName, companyObjectName(id), marshaled, comp.Generation)
		if err != nil {
			if err == storage.GenerationError {
				continue // retry
			}
			return err
		}
		return nil
	}
	return fmt.Errorf("failed to update company after retries (generation conflict)")
}
