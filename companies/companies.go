package companies

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"bokforing/protodb"
	"bokforing/storage"

	"google.golang.org/protobuf/proto"
)

var GenerationWriteError = errors.New("Failed to write to storage. Please try again.")

var (
	companies     Companies
	companiesOnce sync.Once
)

func GetCompanies() *Companies {
	companiesOnce.Do(func() {
		client, err := storage.NewStorageClient()
		if err != nil {
			slog.Error("Failed to create storage client for companies", "error", err)
		}
		companies.Storage = client
		companies.BucketName = storage.BucketName
		companies.ObjectName = "companies.pb"
		companies.Handler = &companies
		companies.UpdateFromStorage()
	})

	return &companies
}

type Companies struct {
	protodb.DBBase
	companies CompaniesProto
}

func (c *Companies) AddCompany(id int32, name string, legalId string, companyType CompanyProtoRow_CompanyType) error {
	c.Rwlock.Lock()
	defer c.Rwlock.Unlock()

	for i := 0; i < 100; i++ {

		newSlice := append([]*CompanyProtoRow(nil), c.companies.Companies...)
		newSlice = append(newSlice, &CompanyProtoRow{
			Id:              id,
			Name:            name,
			LegalId:         legalId,
			CompanyType:     companyType,
			CreatedAtUnixMs: time.Now().UnixMilli(),
			UpdatedAtUnixMs: time.Now().UnixMilli(),
		})

		companiesclone := CompaniesProto{
			Companies: newSlice,
		}

		data, err := proto.Marshal(&companiesclone)
		if err != nil {
			return err
		}

		newGeneration, err := c.Storage.WriteObjectIfGenerationMatch(context.Background(), c.BucketName, c.ObjectName, data, c.Generation)
		if err != nil {
			if errors.Is(err, storage.GenerationError) || err == storage.GenerationError {
				if err := c.DoLoad(); err != nil {
					return err
				}
				continue
			}
			return err
		}

		c.Generation = newGeneration
		proto.Reset(&c.companies)
		c.companies.Companies = newSlice
		return nil
	}

	return GenerationWriteError
}

type Company struct {
	ID          int32
	Name        string
	LegalID     string
	CompanyType CompanyProtoRow_CompanyType
}

func (c *Companies) GetCompanyByID(id int32) *Company {
	c.Rwlock.RLock()
	defer c.Rwlock.RUnlock()
	for _, comp := range c.companies.Companies {
		if comp.Id == id {
			return &Company{
				ID:          comp.Id,
				Name:        comp.Name,
				LegalID:     comp.LegalId,
				CompanyType: comp.CompanyType,
			}
		}
	}
	return nil
}

func (c *Companies) GetNextID() int32 {
	c.Rwlock.RLock()
	defer c.Rwlock.RUnlock()
	var maxID int32
	for _, comp := range c.companies.Companies {
		if comp.Id > maxID {
			maxID = comp.Id
		}
	}
	return maxID + 1
}

func (c *Companies) ReadFromProto(data []byte) error {
	return proto.Unmarshal(data, &c.companies)
}
