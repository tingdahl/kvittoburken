package accounting

import (
	"errors"
	"fmt"
	"strings"

	"bokforing/i18n"
)

// ValidationError represents a domain-level validation error with an i18n error key.
type ValidationError struct {
	Key     string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Key, e.Message)
}

var (
	ErrDateRequired                = &ValidationError{Key: "ERROR_DATE_REQUIRED", Message: "Transaction date is required"}
	ErrInvalidDate                 = &ValidationError{Key: "ERROR_INVALID_DATE", Message: "Invalid transaction date"}
	ErrDescriptionRequired         = &ValidationError{Key: "ERROR_DESCRIPTION_REQUIRED", Message: "Description is required"}
	ErrMinRowsRequired             = &ValidationError{Key: "ERROR_MIN_ROWS_REQUIRED", Message: "Transaction requires at least two non-zero account splits"}
	ErrNotBalanced                 = &ValidationError{Key: "ERROR_NOT_BALANCED", Message: "Transaction debits and credits must be balanced"}
	ErrNoTransactions              = &ValidationError{Key: "ERROR_MIN_ROWS_REQUIRED", Message: "At least one transaction must be provided"}
	ErrTransactionNotFound         = &ValidationError{Key: "ERROR_TRANSACTION_NOT_FOUND", Message: "Transaction not found"}
	ErrDateLocked                  = &ValidationError{Key: "ERROR_DATE_LOCKED", Message: "Transaction date is locked"}
	ErrTransactionCannotBeModified = &ValidationError{Key: "ERROR_TRANSACTION_CANNOT_BE_MODIFIED", Message: "Cancelled or cancelling transactions cannot be modified or deleted"}
	ErrAccountNotFound             = &ValidationError{Key: "ERROR_ACCOUNT_NOT_FOUND", Message: "Account not found"}
	ErrCannotDeleteStandardAccount = &ValidationError{Key: "ERROR_CANNOT_DELETE_STANDARD_ACCOUNT", Message: "Standard BAS accounts cannot be deleted"}
	ErrAccountHasTransactions      = &ValidationError{Key: "ERROR_ACCOUNT_HAS_TRANSACTIONS", Message: "Account cannot be deleted because it is referenced in transactions"}
	ErrInvalidImportOptions        = &ValidationError{Key: "ERROR_INVALID_IMPORT_OPTIONS", Message: "Invalid accounting import options"}
)

// ValidateTransaction validates a transaction row against domain accounting rules.
func ValidateTransaction(row *TransactionRowProto, isInitialBalance bool) error {
	if row == nil {
		return errors.New("transaction row is nil")
	}

	if !isInitialBalance {
		if row.DateId <= 0 {
			return ErrDateRequired
		}
		if _, err := DateIntToTime(row.DateId); err != nil {
			return ErrInvalidDate
		}
		if strings.TrimSpace(row.Description) == "" {
			return ErrDescriptionRequired
		}
	} else {
		if strings.TrimSpace(row.Description) == "" {
			row.Description = i18n.T(i18n.MsgInitialBalance)
		}
	}

	if len(row.Columns) < 2 {
		return ErrMinRowsRequired
	}

	var sum int64 = 0
	nonZeroCount := 0
	for _, val := range row.Columns {
		if val != 0 {
			nonZeroCount++
			sum += val
		}
	}

	if nonZeroCount < 2 {
		return ErrMinRowsRequired
	}

	if sum != 0 {
		return ErrNotBalanced
	}

	return nil
}
