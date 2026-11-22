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

	// Audit Log Messages - Banking
	MsgAuditBankAccountCreate      MessageKey = "AUDIT_BANK_ACCOUNT_CREATE"
	MsgAuditBankAccountUpdate      MessageKey = "AUDIT_BANK_ACCOUNT_UPDATE"
	MsgAuditBankAccountDelete      MessageKey = "AUDIT_BANK_ACCOUNT_DELETE"
	MsgAuditBankTransactionsImport MessageKey = "AUDIT_BANK_TRANSACTIONS_IMPORT"
	MsgAuditBankTransactionDelete  MessageKey = "AUDIT_BANK_TRANSACTION_DELETE"
	MsgAuditBankReconcile          MessageKey = "AUDIT_BANK_RECONCILE"
	MsgAuditBankUnreconcile        MessageKey = "AUDIT_BANK_UNRECONCILE"
	MsgAuditBankReconcileMigrate   MessageKey = "AUDIT_BANK_RECONCILE_MIGRATE"
	MsgAuditBankReconcileUnlink    MessageKey = "AUDIT_BANK_RECONCILE_UNLINK"

	// Audit Log Messages - Accounting
	MsgAuditInitialBalanceSet         MessageKey = "AUDIT_INITIAL_BALANCE_SET"
	MsgAuditTransactionCreate         MessageKey = "AUDIT_TRANSACTION_CREATE"
	MsgAuditTransactionUpdateDetails  MessageKey = "AUDIT_TRANSACTION_UPDATE_DETAILS"
	MsgAuditTransactionUpdateReversal MessageKey = "AUDIT_TRANSACTION_UPDATE_REVERSAL"
	MsgAuditTransactionDelete         MessageKey = "AUDIT_TRANSACTION_DELETE"
	MsgAuditAccountSet                MessageKey = "AUDIT_ACCOUNT_SET"
	MsgAuditAccountDelete             MessageKey = "AUDIT_ACCOUNT_DELETE"
	MsgAuditSettingsUpdate            MessageKey = "AUDIT_SETTINGS_UPDATE"
	MsgAuditAccountingImport          MessageKey = "AUDIT_ACCOUNTING_IMPORT"

	// Audit Log Messages - Files
	MsgAuditFileUpload          MessageKey = "AUDIT_FILE_UPLOAD"
	MsgAuditFileReferenceUpdate MessageKey = "AUDIT_FILE_REFERENCE_UPDATE"
	MsgAuditFileDelete          MessageKey = "AUDIT_FILE_DELETE"

	// Audit Log Messages - Users & Company
	MsgAuditUserRoleSet     MessageKey = "AUDIT_USER_ROLE_SET"
	MsgAuditUserRoleRemoved MessageKey = "AUDIT_USER_ROLE_REMOVED"
	MsgAuditCompanyCreate   MessageKey = "AUDIT_COMPANY_CREATE"
	MsgAuditCompanyDelete   MessageKey = "AUDIT_COMPANY_DELETE"
	MsgAuditCompanyUndelete MessageKey = "AUDIT_COMPANY_UNDELETE"
	MsgAuditCompanyUpdate   MessageKey = "AUDIT_COMPANY_UPDATE"
)

type Locale string

const (
	LocaleSv Locale = "sv"
)

var svMessages = map[MessageKey]string{
	MsgCancelTransaction: "Makulering av verifikation %d",
	MsgInitialBalance:    "Ingående balans",

	// Banking
	MsgAuditBankAccountCreate:      "Skapade bankkonto '%s' (%s %s)",
	MsgAuditBankAccountUpdate:      "Uppdaterade bankkonto #%d ('%s')",
	MsgAuditBankAccountDelete:      "Tog bort bankkonto #%d",
	MsgAuditBankTransactionsImport: "Läste in %d bankhändelse(r) för bankkonto #%d",
	MsgAuditBankTransactionDelete:  "Tog bort bankhändelse #%d från bankkonto #%d",
	MsgAuditBankReconcile:          "Kopplade %d bankhändelse(r) (#%s) till verifikation (#%s)",
	MsgAuditBankUnreconcile:        "Tog bort koppling för %d bankhändelse(r) (#%s) i bankkonto #%d",
	MsgAuditBankReconcileMigrate:   "Flyttade koppling för bankhändelse(r) (#%s) från verifikation #%d till ny verifikation #%d",
	MsgAuditBankReconcileUnlink:    "Tog bort koppling för bankhändelse(r) (#%s) från makulerad verifikation #%d",

	// Accounting
	MsgAuditInitialBalanceSet:         "Uppdaterade ingående balans",
	MsgAuditTransactionCreate:         "Skapade %d verifikation(er) (#%s)",
	MsgAuditTransactionUpdateDetails:  "Uppdaterade verifikation #%d",
	MsgAuditTransactionUpdateReversal: "Ändrade verifikation #%d: makulerad med motverifikation, skapade ny verifikation #%d",
	MsgAuditTransactionDelete:         "Tog bort verifikation #%d: makulerad med motverifikation",
	MsgAuditAccountSet:                "Skapade/uppdaterade konto #%d (%s)",
	MsgAuditAccountDelete:             "Tog bort konto #%d",
	MsgAuditSettingsUpdate:            "Uppdaterade bokföringsinställningar (låst t.o.m: %d)",
	MsgAuditAccountingImport:          "Importerade %d verifikation(er) (ersatte %d, läge: %s)",

	// Files
	MsgAuditFileUpload:          "Laddade upp fil '%s' (#%d, storlek: %d byte)",
	MsgAuditFileReferenceUpdate: "Uppdaterade referens för fil #%d (typ: %s, ID: %d)",
	MsgAuditFileDelete:          "Tog bort fil #%d ('%s')",

	// Users & Company
	MsgAuditUserRoleSet:     "Tilldelade rollen %s till användare %s",
	MsgAuditUserRoleRemoved: "Tog bort åtkomst för användare %s",
	MsgAuditCompanyCreate:   "Skapade företag '%s' (Org: %s)",
	MsgAuditCompanyDelete:   "Tog bort företag #%d",
	MsgAuditCompanyUndelete: "Återställde företag #%d",
	MsgAuditCompanyUpdate:   "Uppdaterade företagsuppgifter (Namn: '%s', Org: %s)",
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
