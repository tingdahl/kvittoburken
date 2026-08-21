// Package i18n provides localized text strings for persistent general ledger entries
// (e.g. system-generated transaction descriptions).
//
// All client-facing UI strings and validation error messages are localized on the
// frontend using symbolic error keys.
package i18n

import "fmt"

type MessageKey string

const (
	// MsgCancelTransaction is the system description for cancellation/reversal verifications.
	MsgCancelTransaction MessageKey = "TX_CANCEL_TRANSACTION"
	// MsgInitialBalance is the default system description for opening balances.
	MsgInitialBalance MessageKey = "TX_INITIAL_BALANCE"
)

type Locale string

const (
	LocaleSv Locale = "sv"
)

var svMessages = map[MessageKey]string{
	MsgCancelTransaction: "Makulering av verifikation %d",
	MsgInitialBalance:    "Ingående balans",
}

var currentLocale = svMessages

// T formats and returns the localized message for the given key in the active locale.
func T(key MessageKey, args ...any) string {
	format, ok := currentLocale[key]
	if !ok {
		return string(key)
	}
	if len(args) > 0 {
		return fmt.Sprintf(format, args...)
	}
	return format
}
