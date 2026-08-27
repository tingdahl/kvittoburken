import { describe, it, expect, vi, beforeEach } from "vitest";
import { showAttachBankTransactionsModal } from "./attach_bank_transactions_modal.js";
import { banking } from "../../proto/compiled_proto.js";

describe("AttachBankTransactionsModal", () => {
    let mockBankingManager: any;

    beforeEach(() => {
        document.body.innerHTML = `
            <div id="attach-bank-transactions-modal" class="modal-overlay hidden">
                <div class="modal-card">
                    <div class="modal-header">
                        <h2 id="attach-bank-tx-modal-title">Koppla bankhändelser</h2>
                        <button type="button" id="attach-bank-tx-modal-close">✕</button>
                    </div>
                    <div class="modal-body" id="attach-bank-tx-modal-body"></div>
                    <div class="modal-footer" id="attach-bank-tx-modal-footer">
                        <div id="attach-bank-tx-summary"></div>
                        <button type="button" id="attach-bank-tx-modal-cancel">Avbryt</button>
                        <button type="button" id="attach-bank-tx-modal-confirm" disabled>Koppla valda</button>
                    </div>
                </div>
            </div>
        `;

        mockBankingManager = {
            getAccounts: vi.fn().mockResolvedValue([
                {
                    accountId: 0,
                    bankName: "Handelsbanken",
                    accountName: "Företagskonto",
                    accountingAccountNumber: 1930,
                    transactions: [
                        {
                            transactionId: 10,
                            dateId: 20260810,
                            amount: 1000, // 10,00 kr
                            text: "Swish 1",
                            transactionIds: [],
                        },
                        {
                            transactionId: 11,
                            dateId: 20260811,
                            amount: 1500, // 15,00 kr
                            text: "Swish 2",
                            transactionIds: [],
                        },
                        {
                            transactionId: 12,
                            dateId: 20260812,
                            amount: 2500, // 25,00 kr
                            text: "Swish 3",
                            transactionIds: [99], // already coupled to another tx
                        },
                    ],
                },
            ]),
        };
    });

    it("renders unassociated transactions and disables confirm when sums do not match", async () => {
        const onConfirmSpy = vi.fn();
        const bankAccount = {
            accountId: 0,
            bankName: "Handelsbanken",
            accountName: "Företagskonto",
            accountingAccountNumber: 1930,
        };

        await showAttachBankTransactionsModal({
            bankingManager: mockBankingManager,
            targets: [{ bankAccount, targetAmount: 2500 }], // Needs 25,00 kr (10,00 kr + 15,00 kr)
            existingSelected: [],
            onConfirm: onConfirmSpy,
        });

        const modal = document.getElementById("attach-bank-transactions-modal")!;
        expect(modal.classList.contains("hidden")).toBe(false);

        const rows = document.querySelectorAll(".attach-modal-checkbox") as NodeListOf<HTMLInputElement>;
        // Should only show tx 10 and 11 (tx 12 is already associated to tx 99)
        expect(rows).toHaveLength(2);

        const confirmBtn = document.getElementById("attach-bank-tx-modal-confirm") as HTMLButtonElement;
        expect(confirmBtn.disabled).toBe(true);

        // Select only first transaction (10,00 kr vs required 25,00 kr)
        rows[0].checked = true;
        rows[0].dispatchEvent(new Event("change"));
        expect(confirmBtn.disabled).toBe(true);

        // Select second transaction (10,00 kr + 15,00 kr = 25,00 kr == targetAmount)
        rows[1].checked = true;
        rows[1].dispatchEvent(new Event("change"));
        expect(confirmBtn.disabled).toBe(false);

        // Click confirm
        confirmBtn.click();
        await new Promise(resolve => setTimeout(resolve, 0));

        expect(onConfirmSpy).toHaveBeenCalledTimes(1);
        const passedItems = onConfirmSpy.mock.calls[0][0];
        expect(passedItems).toHaveLength(2);
        const passedIds = passedItems.map((item: any) => item.transaction.transactionId);
        expect(passedIds).toContain(10);
        expect(passedIds).toContain(11);

        // Modal should close
        expect(modal.classList.contains("hidden")).toBe(true);
    });

    it("pre-selects existing attached transactions", async () => {
        const onConfirmSpy = vi.fn();
        const bankAccount = {
            accountId: 0,
            bankName: "Handelsbanken",
            accountName: "Företagskonto",
            accountingAccountNumber: 1930,
        };

        await showAttachBankTransactionsModal({
            bankingManager: mockBankingManager,
            targets: [{ bankAccount, targetAmount: 1000 }],
            existingSelected: [{
                accountId: 0,
                accountName: "Företagskonto",
                bankName: "Handelsbanken",
                transaction: {
                    transactionId: 10,
                    dateId: 20260810,
                    amount: 1000,
                    text: "Swish 1",
                } as any
            }],
            onConfirm: onConfirmSpy,
        });

        const confirmBtn = document.getElementById("attach-bank-tx-modal-confirm") as HTMLButtonElement;
        expect(confirmBtn.disabled).toBe(false); // Sum matches pre-selected 1000
    });

    it("supports multiple bank account targets (e.g. transfer between accounts)", async () => {
        mockBankingManager.getAccounts.mockResolvedValue([
            {
                accountId: 0,
                bankName: "Handelsbanken",
                accountName: "Företagskonto",
                accountingAccountNumber: 1930,
                transactions: [
                    { transactionId: 10, dateId: 20260810, amount: -100000, text: "Överföring ut" },
                ],
            },
            {
                accountId: 1,
                bankName: "Handelsbanken",
                accountName: "Sparkonto",
                accountingAccountNumber: 1940,
                transactions: [
                    { transactionId: 20, dateId: 20260810, amount: 100000, text: "Överföring in" },
                ],
            }
        ]);

        const onConfirmSpy = vi.fn();
        const accountA = { accountId: 0, bankName: "Handelsbanken", accountName: "Företagskonto", accountingAccountNumber: 1930 };
        const accountB = { accountId: 1, bankName: "Handelsbanken", accountName: "Sparkonto", accountingAccountNumber: 1940 };

        await showAttachBankTransactionsModal({
            bankingManager: mockBankingManager,
            targets: [
                { bankAccount: accountA, targetAmount: -100000 },
                { bankAccount: accountB, targetAmount: 100000 },
            ],
            existingSelected: [],
            onConfirm: onConfirmSpy,
        });

        const rows = document.querySelectorAll(".attach-modal-checkbox") as NodeListOf<HTMLInputElement>;
        expect(rows).toHaveLength(2);

        const confirmBtn = document.getElementById("attach-bank-tx-modal-confirm") as HTMLButtonElement;
        expect(confirmBtn.disabled).toBe(true);

        // Check account A only (-1000 kr)
        rows[0].checked = true;
        rows[0].dispatchEvent(new Event("change"));
        expect(confirmBtn.disabled).toBe(true); // Account B not yet matched

        // Check account B (+1000 kr)
        rows[1].checked = true;
        rows[1].dispatchEvent(new Event("change"));
        expect(confirmBtn.disabled).toBe(false); // Both accounts matched!

        confirmBtn.click();
        await new Promise(resolve => setTimeout(resolve, 0));

        expect(onConfirmSpy).toHaveBeenCalledTimes(1);
        const selectedList = onConfirmSpy.mock.calls[0][0];
        expect(selectedList).toHaveLength(2);
        expect(selectedList[0].accountId).toBe(0);
        expect(selectedList[1].accountId).toBe(1);
    });
});
