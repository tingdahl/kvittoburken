import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { InboxPage } from "./inbox_page.js";
import { banking, files } from "../../proto/compiled_proto.js";
import { setCapabilitiesForTest } from "../../core/capabilities.js";
import * as thumbUtils from "./thumbnail_utils.js";
import { appExtension } from "@app-extension";
import { AddTransactionPage } from "../accounting/add_transaction/add_transaction_page.js";
import * as matchModal from "../banking/match_accounting_transactions_modal.js";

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
            getDownloadUrl: vi.fn().mockResolvedValue("https://mock-storage/file/1"),
            updateFileThumbnail: vi.fn().mockResolvedValue(undefined),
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
        setCapabilitiesForTest(null);

        page = new InboxPage(
            mockFilesManager,
            mockBankingManager,
            mockCompanyManager,
            mockPageManager
        );
    });

    afterEach(() => {
        setCapabilitiesForTest(null);
        document.body.classList.remove("read-only");
        vi.restoreAllMocks();
        vi.unstubAllGlobals();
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

    it("uploads all selected PDF files even when file input is cleared immediately", async () => {
        const liveFiles: File[] = [
            new File([new Uint8Array([0x25, 0x50, 0x44, 0x46])], "first.pdf", { type: "application/pdf" }),
            new File([new Uint8Array([0x25, 0x50, 0x44, 0x46])], "second.pdf", { type: "application/pdf" }),
        ];

        mockFilesManager.uploadFile = vi.fn().mockImplementation(async () => {
            await new Promise((r) => setTimeout(r, 10));
            return {};
        });

        await page.init();
        await page.refresh();

        const fileInput = document.querySelector("#inbox-file-input") as HTMLInputElement;
        let currentValue = "C:\\fakepath\\first.pdf";
        Object.defineProperty(fileInput, "value", {
            configurable: true,
            get: () => currentValue,
            set: (v: string) => {
                currentValue = v;
                if (v === "") {
                    liveFiles.length = 0; // Emulate browser clearing live FileList when input.value = ''
                }
            },
        });
        Object.defineProperty(fileInput, "files", {
            configurable: true,
            get: () => liveFiles as unknown as FileList,
        });

        fileInput.dispatchEvent(new Event("change"));
        await new Promise((r) => setTimeout(r, 60));

        expect(mockFilesManager.uploadFile).toHaveBeenCalledTimes(2);
        expect(mockFilesManager.uploadFile.mock.calls[0][0].name).toBe("first.pdf");
        expect(mockFilesManager.uploadFile.mock.calls[1][0].name).toBe("second.pdf");
        expect(mockFilesManager.getUnassignedFiles).toHaveBeenCalledWith(true);
    });

    it("shows inbox email banner with copy button when incoming_email_domain is configured", async () => {
        setCapabilitiesForTest({ incoming_email_domain: "email.kvittoburken.se" });
        mockCompanyManager.getCompanyDetails = () => ({ id: 123456 });

        const writeText = vi.fn().mockResolvedValue(undefined);
        Object.defineProperty(navigator, "clipboard", {
            configurable: true,
            value: { writeText },
        });

        await page.init();
        await page.refresh();

        expect(mockFilesManager.getUnassignedFiles).toHaveBeenCalledWith(true);

        const addrEl = document.querySelector("#inbox-email-address");
        expect(addrEl?.textContent).toBe("123456@email.kvittoburken.se");

        const copyBtn = document.querySelector("#btn-copy-inbox-email") as HTMLButtonElement;
        expect(copyBtn).not.toBeNull();
        copyBtn.click();
        expect(writeText).toHaveBeenCalledWith("123456@email.kvittoburken.se");
    });

    it("hides inbox email banner when incoming_email_domain is unset", async () => {
        setCapabilitiesForTest(null);
        mockCompanyManager.getCompanyDetails = () => ({ id: 123456 });

        await page.init();
        await page.refresh();

        expect(document.querySelector("#inbox-email-banner")).toBeNull();
    });

    it("lazily backfills missing thumbnails and updates DOM in place", async () => {
        mockCompanyManager.getCompanyDetails = () => ({ id: 123456 });
        const thumbBytes = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
        vi.spyOn(thumbUtils, "generateMicroThumbnail").mockResolvedValue(thumbBytes);
        vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(new Uint8Array([0x25, 0x50, 0x44, 0x46]), { status: 200 })));

        mockFilesManager.getUnassignedFiles = vi.fn().mockResolvedValue([
            files.FileMetadataProto.create({
                fileId: 42,
                name: "emailed.pdf",
                sizeBytes: 512,
                reference: { type: files.ReferenceType.UNASSIGNED, id: 0 },
            }),
        ]);

        await page.init();
        await page.refresh();
        await new Promise((r) => setTimeout(r, 50));

        expect(mockFilesManager.getDownloadUrl).toHaveBeenCalledWith(42);
        expect(mockFilesManager.updateFileThumbnail).toHaveBeenCalledWith(42, thumbBytes);
        const img = document.querySelector('.unassigned-card[data-file-id="42"] .unassigned-card-thumb img') as HTMLImageElement | null;
        expect(img).not.toBeNull();
        expect(img?.src).toContain("data:image/png;base64,");
    });

    it("skips thumbnail backfill in read-only mode", async () => {
        mockCompanyManager.getCompanyDetails = () => ({ id: 123456 });
        vi.spyOn(appExtension, "isReadOnly").mockReturnValue(true);

        mockFilesManager.getUnassignedFiles = vi.fn().mockResolvedValue([
            files.FileMetadataProto.create({
                fileId: 43,
                name: "emailed.pdf",
                sizeBytes: 512,
                reference: { type: files.ReferenceType.UNASSIGNED, id: 0 },
            }),
        ]);

        await page.init();
        await page.refresh();
        await new Promise((r) => setTimeout(r, 30));

        expect(mockFilesManager.getDownloadUrl).not.toHaveBeenCalled();
        expect(mockFilesManager.updateFileThumbnail).not.toHaveBeenCalled();
    });

    it("opens AddTransactionPage with the selected file attached when clicking Bokför", async () => {
        const fileEntry = files.FileMetadataProto.create({
            fileId: 55,
            name: "busskvitto.pdf",
            sizeBytes: 1024,
            reference: { type: files.ReferenceType.UNASSIGNED, id: 0 },
        });
        mockFilesManager.getUnassignedFiles = vi.fn().mockResolvedValue([fileEntry]);
        const openSpy = vi.spyOn(AddTransactionPage, "openWithContext").mockImplementation(() => {});

        await page.init();
        await page.refresh();

        const bookBtn = document.querySelector('.unassigned-card[data-file-id="55"] .inbox-book-btn') as HTMLButtonElement | null;
        expect(bookBtn).not.toBeNull();
        bookBtn!.click();

        expect(openSpy).toHaveBeenCalledWith(mockPageManager, { attachedFiles: [fileEntry] }, "purchase");
    });

    it("opens match modal and reconciles bank transaction to selected GL transactions", async () => {
        const bankAccount = {
            accountId: 1,
            bankName: "Handelsbanken",
            accountName: "Företagskonto",
            accountingAccountNumber: 1930,
        };
        const mockAccountingManager = { getTransactions: vi.fn().mockResolvedValue([]) };
        mockBankingManager.getAccounts = vi.fn().mockResolvedValue([bankAccount]);
        mockBankingManager.reconcile = vi.fn().mockResolvedValue(undefined);
        mockCompanyManager.getAccountingManager = vi.fn().mockReturnValue(mockAccountingManager);

        const modalSpy = vi
            .spyOn(matchModal, "showMatchAccountingTransactionsModal")
            .mockImplementation(async (opts) => {
                await opts.onConfirm([10, 11]);
            });

        await page.init();
        await page.refresh();

        const matchBtn = document.querySelector(
            'tr[data-account-id="1"][data-tx-id="101"] .btn-match-bank-tx'
        ) as HTMLButtonElement | null;
        expect(matchBtn).not.toBeNull();
        matchBtn!.click();

        await new Promise((r) => setTimeout(r, 30));

        expect(modalSpy).toHaveBeenCalledTimes(1);
        expect(modalSpy.mock.calls[0][0].bankAccount).toEqual(bankAccount);
        expect(modalSpy.mock.calls[0][0].bankTransaction.transactionId).toBe(101);
        expect(mockBankingManager.reconcile).toHaveBeenCalledWith(1, [101], [10, 11]);
    });

    it("disables upload, import, booking, matching, and delete controls while keeping preview enabled in read-only mode", async () => {
        mockCompanyManager.getCompanyDetails = () => ({ id: 123456 });
        vi.spyOn(appExtension, "isReadOnly").mockReturnValue(true);
        mockFilesManager.getUnassignedFiles = vi.fn().mockResolvedValue([
            files.FileMetadataProto.create({
                fileId: 77,
                name: "readonly-receipt.pdf",
                sizeBytes: 1024,
                reference: { type: files.ReferenceType.UNASSIGNED, id: 0 },
            }),
        ]);

        await page.init();
        await page.refresh();

        expect((document.querySelector("#btn-read-bank-statement") as HTMLButtonElement).disabled).toBe(true);
        expect((document.querySelector("#inbox-file-input") as HTMLInputElement).disabled).toBe(true);
        expect((document.querySelector("#inbox-bank-statement-input") as HTMLInputElement).disabled).toBe(true);
        expect(document.querySelector("#inbox-dropzone")!.classList.contains("read-only-disabled")).toBe(true);
        expect((document.querySelector(".inbox-book-btn") as HTMLButtonElement).disabled).toBe(true);
        expect((document.querySelector(".inbox-delete-btn") as HTMLButtonElement).disabled).toBe(true);
        expect((document.querySelector(".btn-book-bank-tx") as HTMLButtonElement).disabled).toBe(true);
        expect((document.querySelector(".btn-match-bank-tx") as HTMLButtonElement).disabled).toBe(true);
        expect((document.querySelector(".btn-delete-bank-tx") as HTMLButtonElement).disabled).toBe(true);
        expect((document.querySelector("#inbox-select-all-tx") as HTMLInputElement).disabled).toBe(true);

        // Viewing remains enabled
        expect((document.querySelector(".inbox-view-btn") as HTMLButtonElement).disabled).toBe(false);
    });
});
