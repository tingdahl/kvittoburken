package accounting

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"bokforing/audit"
	"bokforing/i18n"

	"google.golang.org/protobuf/proto"
)

// ImportMode controls how an atomic accounting import merges into the company ledger.
type ImportMode string

const (
	// ImportModeReplacePeriod cancels active transactions in [StartDate, EndDate] and appends imported ones.
	ImportModeReplacePeriod ImportMode = "replace_period"
	// ImportModeAppend appends imported transactions without cancelling existing ones or changing initial balance.
	ImportModeAppend ImportMode = "append"
	// ImportModeReplaceAll resets all transactions and initial balance (only permitted when no period is locked).
	ImportModeReplaceAll ImportMode = "replace_all"
)

// ImportOptions configures an atomic ImportAccounting call.
type ImportOptions struct {
	Mode      ImportMode
	StartDate int32
	EndDate   int32
}

// ImportResult summarizes the outcome of an atomic ImportAccounting call.
type ImportResult struct {
	CreatedCount  int `json:"created_count"`
	ReplacedCount int `json:"replaced_count"`
	AccountsAdded int `json:"accounts_added"`
}

// ParseImportMode parses and validates an ImportMode query parameter.
func ParseImportMode(raw string) (ImportMode, error) {
	switch ImportMode(strings.TrimSpace(raw)) {
	case ImportModeReplacePeriod:
		return ImportModeReplacePeriod, nil
	case ImportModeAppend:
		return ImportModeAppend, nil
	case ImportModeReplaceAll:
		return ImportModeReplaceAll, nil
	default:
		return "", fmt.Errorf("%w: invalid import mode %q", ErrInvalidImportOptions, raw)
	}
}

// ImportAccounting atomically validates and imports accounts, optional initial balance,
// and transactions into the company's accounting ledger in a single docstore.Update.
func (a *AccountingClient) ImportAccounting(
	ctx context.Context,
	payload *AccountingProto,
	opts ImportOptions,
	userId string,
) (*ImportResult, error) {
	if payload == nil {
		return nil, ErrInvalidImportOptions
	}

	switch opts.Mode {
	case ImportModeReplacePeriod:
		if opts.StartDate <= 0 || opts.EndDate < opts.StartDate {
			return nil, ErrInvalidImportOptions
		}
		if _, err := DateIntToTime(opts.StartDate); err != nil {
			return nil, ErrInvalidDate
		}
		if _, err := DateIntToTime(opts.EndDate); err != nil {
			return nil, ErrInvalidDate
		}
	case ImportModeAppend, ImportModeReplaceAll:
		// Valid
	default:
		return nil, ErrInvalidImportOptions
	}

	// Validate all incoming transactions up front before taking the document lock.
	for _, tx := range payload.Transactions {
		if err := ValidateTransaction(tx, false); err != nil {
			return nil, err
		}
	}

	hasInitialBalance := payload.InitialBalance != nil && len(payload.InitialBalance.Columns) > 0
	if hasInitialBalance {
		if err := ValidateTransaction(payload.InitialBalance, true); err != nil {
			return nil, err
		}
	}

	var result ImportResult
	var mutatedTxIDs []int32

	err := a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)
		now := time.Now().UnixMilli()

		lockedUntil := int32(0)
		if doc.Settings != nil {
			lockedUntil = doc.Settings.LockedUntilDateId
		}

		// 1. Lock enforcement
		if lockedUntil > 0 {
			if opts.Mode == ImportModeReplaceAll {
				return ErrDateLocked
			}
			if opts.Mode == ImportModeReplacePeriod && opts.StartDate <= lockedUntil {
				return ErrDateLocked
			}
			for _, tx := range payload.Transactions {
				if tx.DateId <= lockedUntil {
					return ErrDateLocked
				}
			}
		}

		// Identify existing active transactions (neither cancelled nor cancelling)
		cancelledIDs := make(map[int32]bool)
		for _, tx := range doc.Transactions {
			if tx.CancelsTransactionId > 0 {
				cancelledIDs[tx.CancelsTransactionId] = true
			}
		}
		isActive := func(tx *TransactionRowProto) bool {
			return tx.CancelsTransactionId <= 0 && !cancelledIDs[tx.TransactionId]
		}

		var activeToReplace []*TransactionRowProto
		hasEarlierActive := false

		for _, tx := range doc.Transactions {
			if !isActive(tx) {
				continue
			}
			switch opts.Mode {
			case ImportModeReplaceAll:
				activeToReplace = append(activeToReplace, tx)
			case ImportModeReplacePeriod:
				if tx.DateId >= opts.StartDate && tx.DateId <= opts.EndDate {
					if lockedUntil > 0 && tx.DateId <= lockedUntil {
						return ErrDateLocked
					}
					activeToReplace = append(activeToReplace, tx)
				} else if tx.DateId < opts.StartDate {
					hasEarlierActive = true
				}
			case ImportModeAppend:
				if opts.StartDate > 0 && tx.DateId < opts.StartDate {
					hasEarlierActive = true
				}
			}
		}

		// 2. Merge accounts (add missing custom accounts, re-enable disabled accounts)
		existingAccMap := make(map[int32]*AccountProto, len(doc.Accounts))
		for _, acc := range doc.Accounts {
			existingAccMap[acc.Number] = acc
		}
		accountsAdded := 0
		for _, incoming := range payload.Accounts {
			if incoming.Number <= 0 || incoming.Number > 9999 {
				continue
			}
			if existing, ok := existingAccMap[incoming.Number]; ok {
				if existing.Disabled {
					existing.Disabled = false
					existing.UpdatedAtUnixMs = now
					if userId != "" {
						existing.ModifiedBy = []byte(userId)
					}
				}
			} else if !IsStandardAccount(incoming.Number) {
				name := strings.TrimSpace(incoming.Name)
				if name == "" {
					name = fmt.Sprintf("Konto %d", incoming.Number)
				}
				newAcc := &AccountProto{
					Number:          incoming.Number,
					Name:            name,
					Description:     incoming.Description,
					Disabled:        false,
					StandardAccount: false,
					CreatedAtUnixMs: now,
					UpdatedAtUnixMs: now,
				}
				if userId != "" {
					newAcc.CreatedBy = []byte(userId)
					newAcc.ModifiedBy = []byte(userId)
				}
				doc.Accounts = append(doc.Accounts, newAcc)
				existingAccMap[incoming.Number] = newAcc
				accountsAdded++
			}
		}

		// 3. Apply replacement strategy
		mutatedTxIDs = nil
		switch opts.Mode {
		case ImportModeReplaceAll:
			for _, tx := range activeToReplace {
				mutatedTxIDs = append(mutatedTxIDs, tx.TransactionId)
			}
			// Clean-slate reset (only reachable when lockedUntil == 0)
			doc.Transactions = nil
			if hasInitialBalance {
				doc.InitialBalance = buildInitialBalanceRow(payload.InitialBalance, now, userId)
			} else {
				doc.InitialBalance = nil
			}

		case ImportModeReplacePeriod:
			// Cancel active transactions in [StartDate, EndDate] with reversal rows
			highestByYear := make(map[int16]int16)
			for _, tx := range activeToReplace {
				mutatedTxIDs = append(mutatedTxIDs, tx.TransactionId)

				cancelYear := getTransactionYear(tx.TransactionId)
				highest, cached := highestByYear[cancelYear]
				if !cached {
					highest = getHighestNumForYear(doc.Transactions, cancelYear)
				}
				highest++
				highestByYear[cancelYear] = highest

				cancelCols := make(map[int32]int64, len(tx.Columns))
				for k, v := range tx.Columns {
					if v != 0 {
						cancelCols[k] = -v
					}
				}
				cancelRow := &TransactionRowProto{
					TransactionId:        getTransactionID(cancelYear, highest),
					DateId:               tx.DateId,
					Title:                tx.Title,
					Description:          i18n.T(i18n.MsgCancelTransaction, tx.TransactionId),
					CancelsTransactionId: tx.TransactionId,
					Columns:              cancelCols,
					CreatedAtUnixMs:      now,
					UpdatedAtUnixMs:      now,
				}
				if userId != "" {
					cancelRow.CreatedBy = []byte(userId)
					cancelRow.ModifiedBy = []byte(userId)
				}
				doc.Transactions = append(doc.Transactions, cancelRow)
			}

			if !hasEarlierActive && hasInitialBalance {
				doc.InitialBalance = buildInitialBalanceRow(payload.InitialBalance, now, userId)
			}

		case ImportModeAppend:
			// Keep all existing transactions and initial balance untouched
		}

		// 4. Append incoming transactions in chronological order
		incomingTxs := make([]*TransactionRowProto, len(payload.Transactions))
		for i, tx := range payload.Transactions {
			incomingTxs[i] = proto.Clone(tx).(*TransactionRowProto)
		}
		sort.SliceStable(incomingTxs, func(i, j int) bool {
			return incomingTxs[i].DateId < incomingTxs[j].DateId
		})

		highestByYear := make(map[int16]int16)
		for _, tx := range incomingTxs {
			date, err := DateIntToTime(tx.DateId)
			if err != nil {
				return err
			}
			year := int16(date.Year())
			highest, cached := highestByYear[year]
			if !cached {
				highest = getHighestNumForYear(doc.Transactions, year)
			}
			highest++
			highestByYear[year] = highest

			cleanCols := make(map[int32]int64, len(tx.Columns))
			for k, v := range tx.Columns {
				if v != 0 {
					cleanCols[k] = v
				}
			}

			row := &TransactionRowProto{
				TransactionId:   getTransactionID(year, highest),
				DateId:          tx.DateId,
				Title:           tx.Title,
				Description:     tx.Description,
				Columns:         cleanCols,
				CreatedAtUnixMs: now,
				UpdatedAtUnixMs: now,
			}
			if userId != "" {
				row.CreatedBy = []byte(userId)
				row.ModifiedBy = []byte(userId)
			}
			doc.Transactions = append(doc.Transactions, row)
		}

		result = ImportResult{
			CreatedCount:  len(incomingTxs),
			ReplacedCount: len(activeToReplace),
			AccountsAdded: accountsAdded,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Notify mutation listeners so linked files and bank transactions are cleanly unlinked
	for _, oldID := range mutatedTxIDs {
		a.notifyTransactionMutated(ctx, oldID, nil, userId)
	}

	_ = audit.Log(ctx, a.companyId, audit.AuditEntry{
		Module:       audit.ModuleAccounting,
		Action:       "ACCOUNTING_IMPORT",
		HumanSummary: i18n.T(i18n.MsgAuditAccountingImport, result.CreatedCount, result.ReplacedCount, string(opts.Mode)),
		TechnicalDetails: map[string]string{
			"mode":           string(opts.Mode),
			"start_date":     strconv.Itoa(int(opts.StartDate)),
			"end_date":       strconv.Itoa(int(opts.EndDate)),
			"created_count":  strconv.Itoa(result.CreatedCount),
			"replaced_count": strconv.Itoa(result.ReplacedCount),
			"accounts_added": strconv.Itoa(result.AccountsAdded),
		},
	})

	return &result, nil
}

func buildInitialBalanceRow(src *TransactionRowProto, now int64, userId string) *TransactionRowProto {
	cols := make(map[int32]int64, len(src.Columns))
	for k, v := range src.Columns {
		if v != 0 {
			cols[k] = v
		}
	}
	desc := strings.TrimSpace(src.Description)
	if desc == "" {
		desc = i18n.T(i18n.MsgInitialBalance)
	}
	row := &TransactionRowProto{
		TransactionId:   InitialBalanceTransactionID,
		DateId:          0,
		Description:     desc,
		Columns:         cols,
		CreatedAtUnixMs: now,
		UpdatedAtUnixMs: now,
	}
	if userId != "" {
		row.CreatedBy = []byte(userId)
		row.ModifiedBy = []byte(userId)
	}
	return row
}
