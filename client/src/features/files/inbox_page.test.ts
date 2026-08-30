import { describe, it, expect, vi, beforeEach } from "vitest";
import { InboxPage } from "./inbox_page.js";
import { banking } from "../../proto/compiled_proto.js";

// Mock showConfirmationDialog
vi.mock("../../core/utils.js", async (importOriginal) => {
    const original: any = await importOriginal();
    return {
        ...original,
        showConfirmationDialog: vi.fn().mockResolvedValue(true),
    };
});

describe("InboxPage", () => {
    let mockFilesManager: any;
    let mockBankingManager: any;
    let mockCompanyManager: any;
    let mockPageManager: any;
    let page: InboxPage;

    beforeEach(() => {
        document.body.innerHTML = `
            <div id="inbox-panel"></div>
        `;

        mockFilesManager = {
            getUnassignedFiles: vi.fn().mockResolvedValue([]),
            uploadFile: vi.fn().mockResolvedValue({}),
            deleteFile: vi.fn().mockResolvedValue({}),
            getViewFileUrl: vi.fn().mockReturnValue("/viewfile.html?company=1&file=1"),
        };

        mockBankingManager = {
            getAccounts: vi.fn().mockResolvedValue([]),
            getUnassociatedTransactions: vi.fn().mockResolvedValue([
                {
                    accountId: 1,
                    accountName: "Företagskonto",
                    bankName: "Handelsbanken",
                    transaction: banking.BankTransactionProto.create({
                        transactionId: 101,
                        dateId: 20260825,
                        text: "Inbetalning kund",
                        amount: 150000,
                        balanceAfter: 250000,
                    }),
                },
                {
                    accountId: 1,
                    accountName: "Företagskonto",
                    bankName: "Handelsbanken",
                    transaction: banking.BankTransactionProto.create({
                        transactionId: 102,
                        dateId: 20260824,
                        text: "Kontorsmaterial",
                        amount: -25000,
                        balanceAfter: 100000,
                    }),
                },
            ]),
            deleteBankTransaction: vi.fn().mockResolvedValue({}),
            addTransactions: vi.fn().mockResolvedValue({}),
        };

        mockCompanyManager = {};
        mockPageManager = {};

        page = new InboxPage(
            mockFilesManager,
            mockBankingManager,
            mockCompanyManager,
            mockPageManager
        );
    });

    it("renders unassociated transactions with checkboxes and delete selected button", async () => {
        await page.init();
        await page.refresh();

        const checkboxes = document.querySelectorAll(".inbox-tx-checkbox") as NodeListOf<HTMLInputElement>;
        expect(checkboxes.length).toBe(2);

        const deleteSelectedBtn = document.querySelector("#btn-delete-selected-tx") as HTMLButtonElement;
        expect(deleteSelectedBtn).not.toBeNull();
        expect(deleteSelectedBtn.classList.contains("hidden")).toBe(true);
    });

    it("updates selection and deletes selected transactions in bulk", async () => {
        await page.init();
        await page.refresh();

        const selectAll = document.querySelector("#inbox-select-all-tx") as HTMLInputElement;
        const deleteSelectedBtn = document.querySelector("#btn-delete-selected-tx") as HTMLButtonElement;

        // Select all
        selectAll.click();
        expect(deleteSelectedBtn.classList.contains("hidden")).toBe(false);
        expect(deleteSelectedBtn.textContent).toContain("2");

        // Click delete selected
        deleteSelectedBtn.click();

        // Wait a tick for async deletions
        await new Promise((r) => setTimeout(r, 50));

        expect(mockBankingManager.deleteBankTransaction).toHaveBeenCalledTimes(2);
        expect(mockBankingManager.deleteBankTransaction).toHaveBeenCalledWith(1, 101);
        expect(mockBankingManager.deleteBankTransaction).toHaveBeenCalledWith(1, 102);
    });

    it("handles individual checkbox toggle", async () => {
        await page.init();
        await page.refresh();

        const checkboxes = document.querySelectorAll(".inbox-tx-checkbox") as NodeListOf<HTMLInputElement>;
        const deleteSelectedBtn = document.querySelector("#btn-delete-selected-tx") as HTMLButtonElement;

        // Check first transaction
        checkboxes[0].click();
        expect(deleteSelectedBtn.classList.contains("hidden")).toBe(false);
        expect(deleteSelectedBtn.textContent).toContain("1");

        // Uncheck first transaction
        checkboxes[0].click();
        expect(deleteSelectedBtn.classList.contains("hidden")).toBe(true);
    });
});
