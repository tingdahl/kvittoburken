package main

import "time"

type Role string

const (
	RoleReader      Role = "Reader"
	RoleContributor Role = "Contributor"
	RoleAdmin       Role = "Admin"
)

type Company struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type User struct {
	ID        string     `json:"id"`
	Email     string     `json:"email"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeleteAt  *time.Time `json:"delete_at"`
}

type CompanyUser struct {
	CompanyID string    `json:"company_id"`
	UserID    string    `json:"user_id"`
	Role      Role      `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

type EntryType string

const (
	EntryTypeDebit  EntryType = "debit"
	EntryTypeCredit EntryType = "credit"
)

type AccountTemplate struct {
	AccountNumber int    `json:"account_number"`
	Name          string `json:"name"`
}

type Account struct {
	CompanyID     string `json:"company_id"`
	AccountNumber int    `json:"account_number"`
	Name          string `json:"name"`
}

type Transaction struct {
	ID          string            `json:"id"`
	CompanyID   string            `json:"company_id"`
	Date        time.Time         `json:"date"`
	Description string            `json:"description"`
	Lines       []TransactionLine `json:"lines,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
}

type TransactionLine struct {
	ID            string    `json:"id"`
	TransactionID string    `json:"transaction_id"`
	AccountNumber int       `json:"account_number"`
	Amount        int64     `json:"amount"`
	EntryType     EntryType `json:"entry_type"`
	CreatedAt     time.Time `json:"created_at"`
}
