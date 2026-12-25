package skattekonto

import (
	"context"
	"fmt"
	"time"

	"bokforing/accounting"
	"bokforing/banking"
	"bokforing/companies"
)

// ImportResult summarizes a Skattekonto import run.
type ImportResult struct {
	Imported     int
	Skipped      int
	TotalFetched int
	DatumFrom    string
}

// Service coordinates Skattekonto validation, fetching, conversion, and import into banking storage.
type Service struct {
	Config      Config
	Client      Client
	StateSecret string
	Now         func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// ComputeStartDate selects datumFrom (YYYY-MM-DD):
// 1. Latest DateId on the existing Skattekonto bank account (if any transactions exist).
// 2. Earliest DateId across all accounting transactions (if any exist).
// 3. Jan 1 of the current year.
// Always clamped to no earlier than now - MaxLookbackDays (915 days).
func ComputeStartDate(existingAccount *banking.BankAccountProto, ac *accounting.AccountingClient, now time.Time) string {
	var candidate time.Time
	found := false

	if existingAccount != nil && len(existingAccount.Transactions) > 0 {
		var maxDateID int32
		for _, tx := range existingAccount.Transactions {
			if tx.DateId > maxDateID {
				maxDateID = tx.DateId
			}
		}
		if t, err := accounting.DateIntToTime(maxDateID); err == nil {
			candidate = t
			found = true
		}
	}

	if !found && ac != nil {
		allTxs := ac.GetAllTransactions()
		var minDateID int32
		for _, tx := range allTxs {
			if tx.DateId <= 0 {
				continue
			}
			if minDateID == 0 || tx.DateId < minDateID {
				minDateID = tx.DateId
			}
		}
		if minDateID > 0 {
			if t, err := accounting.DateIntToTime(minDateID); err == nil {
				candidate = t
				found = true
			}
		}
	}

	if !found {
		candidate = time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	}

	earliestAllowed := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -MaxLookbackDays)
	if candidate.Before(earliestAllowed) {
		candidate = earliestAllowed
	}

	return candidate.Format("2006-01-02")
}

// ConvertTransactions maps settled Skattekonto transactions (tidigareTransaktioner) into BankTransactionProto rows.
// Upcoming transactions (kommandeTransaktioner) are intentionally ignored.
func ConvertTransactions(resp *TransactionsResponse, accountNumber string) []*banking.BankTransactionProto {
	if resp == nil || len(resp.TidigareTransaktioner) == 0 {
		return nil
	}

	result := make([]*banking.BankTransactionProto, 0, len(resp.TidigareTransaktioner))
	for _, tx := range resp.TidigareTransaktioner {
		if tx.BeloppSkatteverket == nil {
			continue
		}
		dateID, ok := parseISODateToDateID(tx.Transaktionsdatum)
		if !ok {
			continue
		}
		valueDateID, ok := parseISODateToDateID(tx.Ranteberakningsdatum)
		if !ok {
			valueDateID = dateID
		}

		// Skatteverket reports whole SEK without decimals; banking stores ören.
		amount := *tx.BeloppSkatteverket * 100
		text := tx.Transaktionstext
		importHash := banking.CalculateImportHash(accountNumber, dateID, amount, 0, text, "")

		result = append(result, &banking.BankTransactionProto{
			BankTransactionId: tx.TransactionIDString(),
			ImportHash:        importHash,
			DateId:            dateID,
			ValueDateId:       valueDateID,
			Amount:            amount,
			BalanceAfter:      0,
			Text:              text,
		})
	}
	return result
}

func parseISODateToDateID(s string) (int32, bool) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return 0, false
	}
	return int32(accounting.TimeToDateInt(t)), true
}

// ValidateCompanyPrerequisites checks that compID is a corporation with a valid orgnr
// and an enabled BAS 1630 account in the chart of accounts.
func ValidateCompanyPrerequisites(ctx context.Context, compID string) (omfragad string, currency string, err error) {
	comp := companies.GetCompanyByString(compID)
	if comp == nil {
		return "", "", ErrNotCorporation
	}
	if err := comp.UpdateFromStorage(); err != nil {
		return "", "", err
	}
	if comp.Data.CompanyType != companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED {
		return "", "", ErrNotCorporation
	}
	omfragad, err = NormalizeCorporationOrgNr(comp.Data.LegalId)
	if err != nil {
		return "", "", err
	}
	ac, err := accounting.GetAccountingClient(ctx, compID)
	if err != nil {
		return "", "", err
	}
	acc1630 := ac.GetAccountByNumber(SkattekontoAccountingAccountNumber)
	if acc1630 == nil || acc1630.Disabled {
		return "", "", ErrMissingAccountingAccount
	}
	currency = comp.GetCurrency()
	if currency == "" {
		currency = DefaultCurrency
	}
	return omfragad, currency, nil
}

// ImportForCompany fetches settled transactions from Skatteverket and imports them into the company's 1630 bank account.
func (s *Service) ImportForCompany(ctx context.Context, compID string, userID string, accessToken string) (*ImportResult, error) {
	omfragad, currency, err := ValidateCompanyPrerequisites(ctx, compID)
	if err != nil {
		return nil, err
	}

	ac, err := accounting.GetAccountingClient(ctx, compID)
	if err != nil {
		return nil, err
	}
	bc, err := banking.GetBankingClient(ctx, compID)
	if err != nil {
		return nil, err
	}

	var targetAccount *banking.BankAccountProto
	for _, acc := range bc.GetAccounts() {
		if acc.AccountingAccountNumber == SkattekontoAccountingAccountNumber {
			targetAccount = acc
			break
		}
	}

	datumFrom := ComputeStartDate(targetAccount, ac, s.now())
	txResp, err := s.Client.FetchTransactions(ctx, accessToken, omfragad, datumFrom)
	if err != nil {
		return nil, err
	}

	if targetAccount == nil {
		created, err := bc.AddAccount(ctx, &banking.BankAccountProto{
			BankName:                DefaultBankName,
			AccountName:             DefaultAccountName,
			AccountNumber:           omfragad,
			Currency:                currency,
			AccountingAccountNumber: SkattekontoAccountingAccountNumber,
		}, currency, userID)
		if err != nil {
			return nil, fmt.Errorf("failed to create skattekonto bank account: %w", err)
		}
		targetAccount = created
	}

	protoTxs := ConvertTransactions(txResp, targetAccount.AccountNumber)
	if len(protoTxs) == 0 {
		if err := bc.RecordStatementImport(ctx, targetAccount.AccountId, userID); err != nil {
			return nil, fmt.Errorf("failed to record skattekonto import timestamp: %w", err)
		}
		return &ImportResult{
			Imported:     0,
			Skipped:      0,
			TotalFetched: 0,
			DatumFrom:    datumFrom,
		}, nil
	}

	added, err := bc.AddTransactions(ctx, targetAccount.AccountId, protoTxs, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to import skattekonto transactions: %w", err)
	}

	return &ImportResult{
		Imported:     len(added),
		Skipped:      len(protoTxs) - len(added),
		TotalFetched: len(protoTxs),
		DatumFrom:    datumFrom,
	}, nil
}
