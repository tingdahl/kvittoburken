CREATE TABLE account_templates (
    account_number INTEGER PRIMARY KEY CHECK (account_number >= 0 AND account_number <= 9999),
    name VARCHAR(255) NOT NULL
);

CREATE TABLE accounts (
    company_id UUID NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    account_number INTEGER NOT NULL CHECK (account_number >= 0 AND account_number <= 9999),
    name VARCHAR(255) NOT NULL,
    PRIMARY KEY (company_id, account_number)
);

CREATE TABLE transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id UUID NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    date DATE NOT NULL,
    description TEXT NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE transaction_lines (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id UUID NOT NULL REFERENCES transactions(id) ON DELETE CASCADE,
    account_number INTEGER NOT NULL,
    amount BIGINT NOT NULL CHECK (amount >= 0),
    entry_type VARCHAR(10) NOT NULL CHECK (entry_type IN ('debit', 'credit')),
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
