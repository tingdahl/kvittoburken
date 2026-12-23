import { describe, it, expect, vi, beforeEach } from "vitest";
import { TransactionEditor } from "./transaction_editor.js";
import { TransactionDraft } from "../add_transaction/transaction_draft.js";
import { banking } from "../../../proto/compiled_proto.js";
import { I18n } from "../../../core/i18n.js";

describe("TransactionEditor - Coupled Bank Transactions", () => {
    let mockAccountingManager: any;
    let mockBankingManager: any;

    beforeEach(() => {
        I18n.setTranslations({
            ERROR_BANK_TX_SUM_MISMATCH: "Summan av kopplade bankhändelser matchar inte beloppet på konto {account}.",
            COUPLED_BANK_TRANSACTIONS: "Kopplade bankhändelser",
            ATTACH_BANK_TRANSACTION: "Koppla bankhändelse",
            NO_COUPLED_BANK_TRANSACTIONS: "Inga bankhändelser kopplade.",
        });

        mockBankingManager = {
            getAccounts: vi.fn().mockResolvedValue([
                {
                    accountId: 1,
                    bankName: "Handelsbanken",
                    accountName: "Företagskonto",
                    accountingAccountNumber: 1930,
                    transactions: [
                        {
                            transactionId: 101,
                            amount: 1000, // 10,00 kr
                            text: "Swish",
                            transactionIds: [],
                        },
                    ],
                },
            ]),
        };

        mockAccountingManager = {
            getChartOfAccounts: vi.fn().mockResolvedValue([
                { number: 1930, name: "Företagskonto" },
                { number: 3000, name: "Försäljning" },
            ]),
            getSettings: vi.fn().mockResolvedValue({ lockedUntilDateId: 0 }),
            companyManager: {
                getBankingManager: vi.fn().mockReturnValue(mockBankingManager),
                getFilesManager: vi.fn().mockReturnValue({
                    getUnassignedFiles: vi.fn().mockResolvedValue([]),
                }),
            },
        };
    });

    it("detects coupled bank accounts and validates amount equality", async () => {
        const draft = new TransactionDraft();
        draft.date = "2026-08-20";
        draft.description = "Test försäljning";
        draft.mutations = [
            { id: "1", accountNumber: 1930, debit: 1000, credit: 0 },
            { id: "2", accountNumber: 3000, debit: 0, credit: 1000 },
        ];

        const container = document.createElement("div");
        document.body.appendChild(container);

        const editor = new TransactionEditor(mockAccountingManager, draft, {
            mode: "create",
        });

        await editor.mount(container);

        // Check if bank transactions section was rendered
        const bankTxSection = container.querySelector("#tx-editor-bank-tx-section");
        expect(bankTxSection).not.toBeNull();
        expect(bankTxSection?.classList.contains("hidden")).toBe(false);

        // Attach bank transaction with mismatching amount (e.g. 500 öre instead of 1000 öre)
        draft.attachedBankTransactions = [
            {
                accountId: 1,
                accountName: "Företagskonto",
                bankName: "Handelsbanken",
                transaction: banking.BankTransactionProto.create({
                    transactionId: 101,
                    amount: 500, // 5,00 kr
                    text: "Swish del",
                }),
            },
        ];

        const mismatchValidation = editor.validate();
        expect(mismatchValidation.valid).toBe(false);
        expect(mismatchValidation.error).toContain("1930");

        // Now fix amount to match 1000 öre (10,00 kr)
        draft.attachedBankTransactions[0].transaction.amount = 1000;
        const matchValidation = editor.validate();
        expect(matchValidation.valid).toBe(true);

        editor.unmount();
        container.remove();
    });

    it("allows editing a voucher linked to a shared 1:N bank event without single-voucher sum mismatch", async () => {
        const draft = new TransactionDraft();
        draft.date = "2026-08-06";
        draft.description = "Pension del 1 (1:N)";
        draft.mutations = [
            { id: "1", accountNumber: 3000, debit: 1000000, credit: 0 },
            { id: "2", accountNumber: 1930, debit: 0, credit: 1000000 },
        ];
        draft.attachedBankTransactions = [
            {
                accountId: 1,
                accountName: "Företagskonto",
                bankName: "Handelsbanken",
                transaction: banking.BankTransactionProto.create({
                    transactionId: 101,
                    amount: -1548000,
                    text: "Pension & Spar AB",
                    transactionIds: [10, 11],
                }),
            },
        ];

        const container = document.createElement("div");
        document.body.appendChild(container);

        const editor = new TransactionEditor(mockAccountingManager, draft, {
            mode: "correction",
        });

        await editor.mount(container);

        const result = editor.validate();
        expect(result.valid).toBe(true);

        editor.unmount();
        container.remove();
    });
});
