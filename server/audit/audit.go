package audit

import (
	"context"
	"fmt"
	"time"

	"bokforing/common"
	goutilsaudit "github.com/tingdahl/goutils/audit"
)

type AuditModule = string

const (
	ModuleAccounting AuditModule = "ACCOUNTING"
	ModuleBanking    AuditModule = "BANKING"
	ModuleFiles      AuditModule = "FILES"
	ModuleUsers      AuditModule = "USERS"
	ModuleCompany    AuditModule = "COMPANY"
	ModuleSiteAdmin  AuditModule = "SITEADMIN"
)

type AuditEntry = goutilsaudit.AuditEntry

// FormatTimestamp formats a time in the configured default location (e.g. Europe/Stockholm, CET/CEST).
func FormatTimestamp(t time.Time) string {
	return goutilsaudit.FormatTimestamp(t, common.DefaultLocation)
}

// AuditPrefix returns the storage prefix for a company's audit logs.
func AuditPrefix(companyId string) string {
	return fmt.Sprintf("companies/%s/audit/", companyId)
}

// AuditObjectKey returns the unique object key for a single audit log event.
func AuditObjectKey(companyId string, timestampMs int64, id string) string {
	return goutilsaudit.ObjectKey(AuditPrefix(companyId), timestampMs, id)
}

// Log records an audit entry to the company's audit log store in object storage.
func Log(ctx context.Context, companyId string, entry AuditEntry) error {
	if companyId == "" {
		return fmt.Errorf("companyId is required for audit log")
	}
	return goutilsaudit.Log(ctx, nil, AuditPrefix(companyId), entry, common.DefaultLocation)
}

// GetAuditLogs reads and returns all audit log entries for a company ordered chronologically.
func GetAuditLogs(ctx context.Context, companyId string, limit int) ([]AuditEntry, error) {
	return goutilsaudit.Query(ctx, nil, AuditPrefix(companyId), limit)
}

