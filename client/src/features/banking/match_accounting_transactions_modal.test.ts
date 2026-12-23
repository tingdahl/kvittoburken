import { describe, it, expect, vi, beforeEach } from "vitest";
import { showMatchAccountingTransactionsModal } from "./match_accounting_transactions_modal.js";

describe("MatchAccountingTransactionsModal", () => {
    let mockBankingManager: any;
    let mockAccountingManager: any;

    const bankAccount = {
        accountId: 1,
        bankName: "Handelsbanken",
        accountName: "Affärskonto",
        accountingAccountNumber: 1930,
    };

    beforeEach(() => {
        document.body.innerHTML = `
            <div id="match-accounting-transactions-modal" class="modal-overlay hidden">
                <div class="modal-card modal-card-lg">
                    <div class="modal-header">
                        <h2 id="match-acc-tx-modal-title">Koppla till befintliga verifikationer</h2>
                        <button type="button" id="match-acc-tx-modal-close">✕</button>
                    </div>
                    <div class="modal-body" id="match-acc-tx-modal-body"></div>
                    <div class="modal-footer flex-between" id="match-acc-tx-modal-footer">
                        <div id="match-acc-tx-summary"></div>
                        <div class="modal-footer-actions">
                            <button type="button" id="match-acc-tx-modal-cancel">Avbryt</button>
                            <button type="button" id="match-acc-tx-modal-confirm" disabled>Koppla valda</button>
                        </div>
                    </div>
                </div>
            </div>
        `;

        mockBankingManager = {
            getAccounts: vi.fn().mockResolvedValue([
                {
                    ...bankAccount,
                    transactions: [
                        {
                            transactionId: 10,
                            dateId: 20260806,
                            amount: -1548000,
                            text: "Pension & Spar AB",
                            transactionIds: [],
                        },
                        {
                            transactionId: 11,
                            dateId: 20260801,
                            amount: -50000,
                            text: "Already matched event",
                            transactionIds: [5], // GL tx 5 is already coupled on this bank account
                        },
                    ],
                },
            ]),
        };

        mockAccountingManager = {
            getTransactions: vi.fn().mockResolvedValue([
                {
                    transactionId: 1,
                    dateId: 20260806,
                    description: "Pension del 1",
                    columns: { 7410: 1000000, 1930: -1000000 },
                },
                {
                    transactionId: 2,
                    dateId: 20260806,
                    description: "Pension del 2",
                    columns: { 7410: 548000, 1930: -548000 },
                },
                {
                    // Cancelled original tx
                    transactionId: 3,
                    dateId: 20260805,
                    description: "Stornod original",
                    columns: { 7410: 1548000, 1930: -1548000 },
                },
                {
                    // Cancellation tx referencing tx 3
                    transactionId: 4,
                    dateId: 20260805,
                    cancelsTransactionId: 3,
                    description: "Storno av 3",
                    columns: { 7410: -1548000, 1930: 1548000 },
                },
                {
                    // Already coupled to bank tx 11
                    transactionId: 5,
                    dateId: 20260801,
                    description: "Redan kopplad",
                    columns: { 6110: 50000, 1930: -50000 },
                },
                {
                    // No mutation on account 1930
                    transactionId: 6,
                    dateId: 20260804,
                    description: "Annat konto",
                    columns: { 6110: 25000, 2893: -25000 },
                },
            ]),
        };
    });

    it("filters out cancelled, already-coupled, and non-matching-account GL transactions", async () => {
        await showMatchAccountingTransactionsModal({
            accountingManager: mockAccountingManager,
            bankingManager: mockBankingManager,
            bankAccount,
            bankTransaction: {
                transactionId: 10,
                dateId: 20260806,
                amount: -1548000,
                text: "Pension & Spar AB",
            },
            onConfirm: vi.fn(),
        });

        const rows = document.querySelectorAll(".match-acc-modal-checkbox") as NodeListOf<HTMLInputElement>;
        expect(rows).toHaveLength(2);
        const ids = Array.from(rows).map((cb) => cb.getAttribute("data-tx-id"));
        expect(ids).toContain("1");
        expect(ids).toContain("2");
    });

    it("supports 1:1 matching and enables confirm only when amounts match", async () => {
        mockAccountingManager.getTransactions.mockResolvedValue([
            {
                transactionId: 20,
                dateId: 20260806,
                description: "Exakt match",
                columns: { 7410: 1548000, 1930: -1548000 },
            },
            {
                transactionId: 21,
                dateId: 20260806,
                description: "Fel belopp",
                columns: { 7410: 100000, 1930: -100000 },
            },
        ]);

        const onConfirmSpy = vi.fn();
        await showMatchAccountingTransactionsModal({
            accountingManager: mockAccountingManager,
            bankingManager: mockBankingManager,
            bankAccount,
            bankTransaction: {
                transactionId: 10,
                dateId: 20260806,
                amount: -1548000,
                text: "Pension & Spar AB",
            },
            onConfirm: onConfirmSpy,
        });

        const confirmBtn = document.getElementById("match-acc-tx-modal-confirm") as HTMLButtonElement;
        expect(confirmBtn.disabled).toBe(true);

        const wrongCb = document.querySelector('.match-acc-modal-checkbox[data-tx-id="21"]') as HTMLInputElement;
        wrongCb.checked = true;
        wrongCb.dispatchEvent(new Event("change"));
        expect(confirmBtn.disabled).toBe(true);

        wrongCb.checked = false;
        wrongCb.dispatchEvent(new Event("change"));
        const exactCb = document.querySelector('.match-acc-modal-checkbox[data-tx-id="20"]') as HTMLInputElement;
        exactCb.checked = true;
        exactCb.dispatchEvent(new Event("change"));
        expect(confirmBtn.disabled).toBe(false);

        confirmBtn.click();
        await new Promise((resolve) => setTimeout(resolve, 0));

        expect(onConfirmSpy).toHaveBeenCalledTimes(1);
        expect(onConfirmSpy).toHaveBeenCalledWith([20]);
        expect(document.getElementById("match-accounting-transactions-modal")!.classList.contains("hidden")).toBe(true);
    });

    it("supports 1:N matching across multiple GL transactions summing to the bank event", async () => {
        const onConfirmSpy = vi.fn();
        await showMatchAccountingTransactionsModal({
            accountingManager: mockAccountingManager,
            bankingManager: mockBankingManager,
            bankAccount,
            bankTransaction: {
                transactionId: 10,
                dateId: 20260806,
                amount: -1548000,
                text: "Pension & Spar AB",
            },
            onConfirm: onConfirmSpy,
        });

        const modal = document.getElementById("match-accounting-transactions-modal")!;
        expect(modal.classList.contains("hidden")).toBe(false);

        const confirmBtn = document.getElementById("match-acc-tx-modal-confirm") as HTMLButtonElement;
        expect(confirmBtn.disabled).toBe(true);

        const cb1 = document.querySelector('.match-acc-modal-checkbox[data-tx-id="1"]') as HTMLInputElement;
        cb1.checked = true;
        cb1.dispatchEvent(new Event("change"));
        expect(confirmBtn.disabled).toBe(true);

        const cb2 = document.querySelector('.match-acc-modal-checkbox[data-tx-id="2"]') as HTMLInputElement;
        cb2.checked = true;
        cb2.dispatchEvent(new Event("change"));
        expect(confirmBtn.disabled).toBe(false);

        confirmBtn.click();
        await new Promise((resolve) => setTimeout(resolve, 0));

        expect(onConfirmSpy).toHaveBeenCalledTimes(1);
        const passedIds = onConfirmSpy.mock.calls[0][0] as number[];
        expect(passedIds).toHaveLength(2);
        expect(passedIds).toContain(1);
        expect(passedIds).toContain(2);
        expect(modal.classList.contains("hidden")).toBe(true);
    });
});
