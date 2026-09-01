package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"bokforing/common"
	"bokforing/observability"
	"bokforing/storage"

	"github.com/google/uuid"
)

type AuditModule string

const (
	ModuleAccounting AuditModule = "ACCOUNTING"
	ModuleBanking    AuditModule = "BANKING"
	ModuleFiles      AuditModule = "FILES"
	ModuleUsers      AuditModule = "USERS"
	ModuleCompany    AuditModule = "COMPANY"
	ModuleSiteAdmin  AuditModule = "SITEADMIN"
)

type AuditEntry struct {
	ID                 string            `json:"id"`
	TimestampUnixMs    int64             `json:"timestamp_unix_ms"`
	TimestampFormatted string            `json:"timestamp_formatted"`
	UserID             string            `json:"user_id,omitempty"`
	UserEmail          string            `json:"user_email,omitempty"`
	UserName           string            `json:"user_name,omitempty"`
	OIDCIssuer         string            `json:"oidc_issuer,omitempty"`
	OIDCSub            string            `json:"oidc_sub,omitempty"`
	IPAddress          string            `json:"ip_address,omitempty"`
	UserAgent          string            `json:"user_agent,omitempty"`
	TraceID            string            `json:"trace_id,omitempty"`
	SessionID          string            `json:"session_id,omitempty"`
	Module             AuditModule       `json:"module"`
	Action             string            `json:"action"`
	HumanSummary       string            `json:"human_summary"`
	TechnicalDetails   map[string]string `json:"technical_details,omitempty"`
}

// FormatTimestamp formats a time in the configured default location (e.g. Europe/Stockholm, CET/CEST).
func FormatTimestamp(t time.Time) string {
	loc := common.DefaultLocation
	if loc == nil {
		var err error
		loc, err = time.LoadLocation("Europe/Stockholm")
		if err != nil {
			loc = time.UTC
		}
	}
	return t.In(loc).Format("2006-01-02 15:04:05 MST")
}

// AuditPrefix returns the S3 prefix for a company's audit logs.
func AuditPrefix(companyId string) string {
	return fmt.Sprintf("companies/%s/audit/", companyId)
}

// AuditObjectKey returns the unique object key for a single audit log event.
func AuditObjectKey(companyId string, timestampMs int64, id string) string {
	return fmt.Sprintf("companies/%s/audit/%d_%s.json", companyId, timestampMs, id)
}

// Log records an audit entry to the company's audit log store in S3/object storage.
func Log(ctx context.Context, companyId string, entry AuditEntry) error {
	if companyId == "" {
		return fmt.Errorf("companyId is required for audit log")
	}

	now := time.Now()
	if entry.TimestampUnixMs == 0 {
		entry.TimestampUnixMs = now.UnixMilli()
	}
	if entry.ID == "" {
		entry.ID = uuid.New().String()
	}
	if entry.TimestampFormatted == "" {
		entry.TimestampFormatted = FormatTimestamp(time.UnixMilli(entry.TimestampUnixMs))
	}

	// Enrich from User in context if not explicitly set
	if entry.UserID == "" {
		entry.UserID = observability.GetUserIDFromContext(ctx)
	}
	if entry.UserEmail == "" {
		entry.UserEmail = observability.GetEmailFromContext(ctx)
	}
	if entry.UserName == "" {
		entry.UserName = observability.GetUserNameFromContext(ctx)
	}
	if entry.OIDCIssuer == "" {
		entry.OIDCIssuer = observability.GetOIDCIssuerFromContext(ctx)
	}
	if entry.OIDCSub == "" {
		entry.OIDCSub = observability.GetOIDCSubFromContext(ctx)
	}

	// Enrich network & request metadata from context if not explicitly set
	if entry.IPAddress == "" {
		entry.IPAddress = observability.GetClientIPFromContext(ctx)
	}
	if entry.UserAgent == "" {
		entry.UserAgent = observability.GetUserAgentFromContext(ctx)
	}
	if entry.TraceID == "" {
		entry.TraceID = observability.GetTraceID(ctx)
	}
	if entry.SessionID == "" {
		entry.SessionID = observability.GetSessionID(ctx)
	}

	data, err := json.Marshal(entry)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to marshal audit entry", "error", err, "companyId", companyId)
		return err
	}

	client, err := storage.NewStorageClient()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to create storage client for audit log", "error", err, "companyId", companyId)
		return err
	}

	objectKey := AuditObjectKey(companyId, entry.TimestampUnixMs, entry.ID)
	_, err = client.WriteObject(ctx, storage.BucketName, objectKey, data)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to write audit log object", "key", objectKey, "error", err, "companyId", companyId)
		return err
	}

	return nil
}

// GetAuditLogs reads and returns all audit log entries for a company ordered chronologically.
func GetAuditLogs(ctx context.Context, companyId string, limit int) ([]AuditEntry, error) {
	client, err := storage.NewStorageClient()
	if err != nil {
		return nil, fmt.Errorf("failed to create storage client: %w", err)
	}

	prefix := AuditPrefix(companyId)
	objects, err := client.ListObjects(ctx, storage.BucketName, prefix)
	if err != nil {
		return nil, fmt.Errorf("failed to list audit objects: %w", err)
	}

	if len(objects) == 0 {
		return []AuditEntry{}, nil
	}

	entries := make([]AuditEntry, 0, len(objects))
	var mu sync.Mutex
	var wg sync.WaitGroup
	semaphore := make(chan struct{}, 16) // bounded concurrency

	for _, obj := range objects {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			data, _, err := client.ReadObject(ctx, storage.BucketName, key)
			if err != nil {
				slog.WarnContext(ctx, "Failed to read audit object", "key", key, "error", err)
				return
			}

			var item AuditEntry
			if err := json.Unmarshal(data, &item); err != nil {
				slog.WarnContext(ctx, "Failed to unmarshal audit object", "key", key, "error", err)
				return
			}

			mu.Lock()
			entries = append(entries, item)
			mu.Unlock()
		}(obj.Key)
	}

	wg.Wait()

	// Sort chronologically ascending (oldest first)
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].TimestampUnixMs == entries[j].TimestampUnixMs {
			return entries[i].ID < entries[j].ID
		}
		return entries[i].TimestampUnixMs < entries[j].TimestampUnixMs
	})

	if limit > 0 && len(entries) > limit {
		// Return the most recent entries up to limit
		entries = entries[len(entries)-limit:]
	}

	return entries, nil
}
