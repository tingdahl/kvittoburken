import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { appExtension } from "@app-extension";
import { BankAccountsPage } from "./bank_accounts_page.js";
import { banking, accounting } from "../../proto/compiled_proto.js";

describe("BankAccountsPage", () => {
    let mockBankingManager: any;
    let mockAccountingManager: any;
    let mockCompanyManager: any;
    let page: BankAccountsPage;

    beforeEach(() => {
        document.body.innerHTML = `
            <div id="bank-accounts-panel">
                <button type="button" id="add-bank-account-button">Add Bank Account</button>
                <table id="bank-accounts-table">
                    <tbody id="bank-accounts-table-body"></tbody>
                </table>
            </div>
            <div id="bank-account-modal" style="display: none;">
                <h2 id="bank-account-modal-title"></h2>
                <button type="button" id="bank-account-modal-close-button">&times;</button>
                <input type="text" id="bank-account-modal-bank-input">
                <input type="text" id="bank-account-modal-name-input">
                <input type="text" id="bank-account-modal-clearing-input">
                <input type="text" id="bank-account-modal-number-input">
                <input type="text" id="bank-account-modal-iban-input">
                <input type="text" id="bank-account-modal-bic-input">
                <select id="bank-account-modal-accounting-select"></select>
                <p id="bank-account-modal-status"></p>
                <button type="button" id="bank-account-modal-cancel-button">Cancel</button>
                <button type="button" id="bank-account-modal-save-button">Save</button>
            </div>
        `;

        mockBankingManager = {
            getAccounts: vi.fn().mockResolvedValue([
                banking.BankAccountProto.create({
                    accountId: 0,
                    bankName: "Handelsbanken",
                    accountName: "Företagskonto",
                    clearingNumber: "6846",
                    accountNumber: "470373628",
                    accountingAccountNumber: 1930,
                }),
            ]),
            createAccount: vi.fn().mockResolvedValue({}),
            updateAccount: vi.fn().mockResolvedValue({}),
            deleteAccount: vi.fn().mockResolvedValue({}),
        };

        mockAccountingManager = {
            getAccounts: vi.fn().mockResolvedValue([
                accounting.AccountProto.create({
                    number: 1510,
                    name: "Kundfordringar",
                }),
                accounting.AccountProto.create({
                    number: 1930,
                    name: "Företagskonto / checkkonto",
                }),
                accounting.AccountProto.create({
                    number: 1940,
                    name: "Övriga bankkonton",
                }),
                accounting.AccountProto.create({
                    number: 2081,
                    name: "Aktiekapital",
                }),
                accounting.AccountProto.create({
                    number: 3001,
                    name: "Försäljning",
                }),
            ]),
        };

        mockCompanyManager = {
            getCurrency: vi.fn().mockReturnValue("SEK"),
            getCompanyId: vi.fn().mockReturnValue("123"),
        };

        page = new BankAccountsPage(mockBankingManager, mockAccountingManager, mockCompanyManager);
    });

    afterEach(() => {
        vi.restoreAllMocks();
        document.body.className = "";
    });

    it("initializes and renders accounts in table", async () => {
        await page.init();
        await page.refresh();

        const tableBody = document.getElementById("bank-accounts-table-body")!;
        expect(tableBody.children.length).toBe(1);

        const row = tableBody.children[0];
        expect(row.textContent).toContain("Företagskonto");
        expect(row.textContent).toContain("1930 - Företagskonto / checkkonto");
    });

    it("opens add modal and saves new account with only mandatory fields", async () => {
        await page.init();
        await page.refresh();

        const addBtn = document.getElementById("add-bank-account-button")!;
        addBtn.click();

        const modal = document.getElementById("bank-account-modal")!;
        expect(modal.style.display).toBe("flex");

        // Only fill Name and Coupled Account
        (document.getElementById("bank-account-modal-name-input") as HTMLInputElement).value = "Sparkonto";
        (document.getElementById("bank-account-modal-accounting-select") as HTMLSelectElement).value = "1930";

        const saveBtn = document.getElementById("bank-account-modal-save-button")!;
        await saveBtn.click();

        expect(mockBankingManager.createAccount).toHaveBeenCalledWith(
            expect.objectContaining({
                accountName: "Sparkonto",
                accountingAccountNumber: 1930,
                currency: "SEK",
            })
        );
        expect(modal.style.display).toBe("none");
    });

    it("displays error if name or coupled account is missing", async () => {
        await page.init();
        await page.refresh();

        const addBtn = document.getElementById("add-bank-account-button")!;
        addBtn.click();

        const statusEl = document.getElementById("bank-account-modal-status")!;
        const saveBtn = document.getElementById("bank-account-modal-save-button")!;

        // Missing Name
        (document.getElementById("bank-account-modal-name-input") as HTMLInputElement).value = "";
        (document.getElementById("bank-account-modal-accounting-select") as HTMLSelectElement).value = "1930";
        await saveBtn.click();
        expect(statusEl.textContent).toBe("ERROR_ACCOUNT_NAME_REQUIRED");

        // Missing coupled account
        (document.getElementById("bank-account-modal-name-input") as HTMLInputElement).value = "Sparkonto";
        (document.getElementById("bank-account-modal-accounting-select") as HTMLSelectElement).value = "0";
        await saveBtn.click();
        expect(statusEl.textContent).toBe("ERROR_LINKED_ACCOUNT_REQUIRED");
    });

    it("opens edit modal and updates existing account", async () => {
        await page.init();
        await page.refresh();

        const editBtn = document.querySelector(".account-action-btn") as HTMLButtonElement;
        expect(editBtn).not.toBeNull();
        editBtn.click();

        const modal = document.getElementById("bank-account-modal")!;
        expect(modal.style.display).toBe("flex");

        const nameInput = document.getElementById("bank-account-modal-name-input") as HTMLInputElement;
        expect(nameInput.value).toBe("Företagskonto");
        nameInput.value = "Huvudkonto";

        const saveBtn = document.getElementById("bank-account-modal-save-button")!;
        await saveBtn.click();

        expect(mockBankingManager.updateAccount).toHaveBeenCalledWith(
            0,
            expect.objectContaining({
                bankName: "Handelsbanken",
                accountName: "Huvudkonto",
                currency: "SEK",
            })
        );
    });

    it("confirms and deletes account", async () => {
        vi.spyOn(window, "confirm").mockReturnValue(true);

        await page.init();
        await page.refresh();

        const deleteBtns = document.querySelectorAll(".account-action-btn");
        const deleteBtn = deleteBtns[1] as HTMLButtonElement;
        deleteBtn.click();

        expect(mockBankingManager.deleteAccount).toHaveBeenCalledWith(0);
    });

    it("filters accounting accounts dropdown to only show accounts 1900 to 1999", async () => {
        await page.init();
        await page.refresh();

        const select = document.getElementById("bank-account-modal-accounting-select") as HTMLSelectElement;
        const optionValues = Array.from(select.options).map(opt => opt.value);

        // Should contain default (0), 1930, 1940
        expect(optionValues).toEqual(["0", "1930", "1940"]);
        // Should NOT contain 1510, 2081, 3001
        expect(optionValues).not.toContain("1510");
        expect(optionValues).not.toContain("2081");
        expect(optionValues).not.toContain("3001");
    });

    it("disables add, edit, and delete controls and ignores clicks in read-only mode", async () => {
        vi.spyOn(appExtension, "isReadOnly").mockReturnValue(true);

        const addBtn = document.getElementById("add-bank-account-button") as HTMLButtonElement;
        addBtn.setAttribute("data-write-action", "");

        await page.init();
        await page.refresh();

        expect(addBtn.disabled).toBe(true);
        const rowBtns = document.querySelectorAll(".account-action-btn") as NodeListOf<HTMLButtonElement>;
        expect(rowBtns).toHaveLength(2);
        expect(rowBtns[0].disabled).toBe(true);
        expect(rowBtns[1].disabled).toBe(true);

        addBtn.click();
        expect(document.getElementById("bank-account-modal")!.style.display).toBe("none");
        expect(mockBankingManager.createAccount).not.toHaveBeenCalled();
        expect(mockBankingManager.deleteAccount).not.toHaveBeenCalled();
    });
});
