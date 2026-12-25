import { describe, it, expect, vi, beforeEach } from "vitest";
import {
    CompanySummaryPage,
    getPeriodDateRange,
    calculateYoYPercentChange,
    getEffectiveLastStatementImportMs,
    isStatementStale,
    PANEL_PNL,
    PANEL_INBOX,
    PANEL_BALANCE_SHEET,
    PANEL_BANK_ACCOUNTS,
    PERIOD_YTD,
    PERIOD_QUARTER,
    PERIOD_MONTH,
} from "./company_summary_page.js";
import { companies, accounting, banking, files } from "../../proto/compiled_proto.js";

describe("CompanySummaryPage pure helpers", () => {
    it("computes date ranges for month, quarter, and YTD including leap year clamping", () => {
        const regularDate = new Date(2026, 11, 25); // 2026-12-25
        expect(getPeriodDateRange(PERIOD_MONTH, regularDate)).toEqual({
            startDateId: 20261201,
            endDateId: 20261225,
        });
        expect(getPeriodDateRange(PERIOD_QUARTER, regularDate)).toEqual({
            startDateId: 20261001,
            endDateId: 20261225,
        });
        expect(getPeriodDateRange(PERIOD_YTD, regularDate)).toEqual({
            startDateId: 20260101,
            endDateId: 20261225,
            prevYearStartDateId: 20250101,
            prevYearEndDateId: 20251225,
        });

        // Leap day 2024-02-29 -> prior year 2023-02-28
        const leapDate = new Date(2024, 1, 29);
        expect(getPeriodDateRange(PERIOD_YTD, leapDate)).toEqual({
            startDateId: 20240101,
            endDateId: 20240229,
            prevYearStartDateId: 20230101,
            prevYearEndDateId: 20230228,
        });
    });

    it("calculates YoY percent change safely including zero previous and sign flips", () => {
        expect(calculateYoYPercentChange(12000, 10000)).toBe(20);
        expect(calculateYoYPercentChange(8000, 10000)).toBe(-20);
        expect(calculateYoYPercentChange(5000, 0)).toBeNull();
        // Sign flip recovery: -10000 -> +5000 is +150%
        expect(calculateYoYPercentChange(5000, -10000)).toBe(150);
    });

    it("prefers explicit lastStatementImportedAtUnixMs over transaction createdAtUnixMs", () => {
        const txCreated = new Date(2026, 11, 10).getTime();
        const explicitTs = new Date(2026, 11, 20).getTime();

        const withExplicit: banking.IBankAccountProto = {
            lastStatementImportedAtUnixMs: explicitTs,
            transactions: [{ createdAtUnixMs: txCreated }],
        };
        expect(getEffectiveLastStatementImportMs(withExplicit)).toBe(explicitTs);

        const withFallback: banking.IBankAccountProto = {
            lastStatementImportedAtUnixMs: 0,
            transactions: [
                { createdAtUnixMs: new Date(2026, 10, 1).getTime() },
                { createdAtUnixMs: txCreated },
            ],
        };
        expect(getEffectiveLastStatementImportMs(withFallback)).toBe(txCreated);

        expect(getEffectiveLastStatementImportMs({ transactions: [] })).toBe(0);
    });

    it("marks statements stale if never imported or before the 1st of current month", () => {
        const now = new Date(2026, 11, 25, 12, 0, 0); // 2026-12-25
        expect(isStatementStale(0, now)).toBe(true);
        expect(isStatementStale(new Date(2026, 10, 30, 23, 59, 59).getTime(), now)).toBe(true);
        expect(isStatementStale(new Date(2026, 11, 1, 0, 0, 0).getTime(), now)).toBe(false);
        expect(isStatementStale(new Date(2026, 11, 20, 10, 0, 0).getTime(), now)).toBe(false);
    });
});

describe("CompanySummaryPage", () => {
    const fixedNow = new Date(2026, 11, 25, 12, 0, 0); // 2026-12-25

    const baseAccounts: accounting.IAccountProto[] = [
        { number: 1630, name: "Skattekonto", disabled: false },
        { number: 1930, name: "Företagskonto", disabled: false },
        { number: 1940, name: "Sparkonto", disabled: false },
        { number: 3001, name: "Försäljning tjänster", disabled: false },
        { number: 6540, name: "IT-tjänster", disabled: false },
    ];

    const baseTransactions: accounting.ITransactionRowProto[] = [
        // 2025 YTD: revenue 1000 kr, cost 500 kr -> net 500 kr
        {
            transactionId: 20250001,
            dateId: 20250615,
            columns: { 1930: 100000, 3001: -100000 },
        },
        {
            transactionId: 20250002,
            dateId: 20250620,
            columns: { 1930: -50000, 6540: 50000 },
        },
        // 2026 Q1: revenue 1500 kr, cost 400 kr
        {
            transactionId: 20260001,
            dateId: 20260210,
            columns: { 1930: 150000, 3001: -150000 },
        },
        {
            transactionId: 20260002,
            dateId: 20260215,
            columns: { 1930: -40000, 6540: 40000 },
        },
        // 2026 Dec: revenue 500 kr, Skattekonto balance 250 kr
        {
            transactionId: 20260003,
            dateId: 20261210,
            columns: { 1930: 50000, 3001: -50000 },
        },
        {
            transactionId: 20260004,
            dateId: 20261212,
            columns: { 1630: 25000, 1930: -25000 },
        },
    ];

    const baseBankAccounts: banking.IBankAccountProto[] = [
        {
            accountId: 1,
            bankName: "Handelsbanken",
            accountName: "Affärskonto",
            accountingAccountNumber: 1930,
            lastStatementImportedAtUnixMs: new Date(2026, 11, 20).getTime(), // fresh (Dec)
            transactions: [
                { transactionId: 1, dateId: 20261210, amount: 50000, transactionIds: [] }, // unassociated
                { transactionId: 2, dateId: 20261205, amount: -10000, transactionIds: [20260002] }, // linked
            ],
        },
        {
            accountId: 2,
            bankName: "Swedbank",
            accountName: "Sparkonto",
            accountingAccountNumber: 1940,
            lastStatementImportedAtUnixMs: new Date(2026, 10, 15).getTime(), // stale (Nov)
            transactions: [],
        },
        {
            accountId: 3,
            bankName: "Skatteverket",
            accountName: "Skattekonto",
            accountingAccountNumber: 1630,
            lastStatementImportedAtUnixMs: new Date(2026, 10, 10).getTime(), // stale (Nov)
            transactions: [
                { transactionId: 1, dateId: 20261110, amount: 25000, transactionIds: [] }, // unassociated
            ],
        },
    ];

    const baseFiles: files.IFileMetadataProto[] = [
        { fileId: 1, name: "kvitto.pdf", reference: { type: files.ReferenceType.UNASSIGNED, id: 0 } },
        { fileId: 2, name: "faktura.pdf", reference: { type: files.ReferenceType.UNASSIGNED, id: 0 } },
    ];

    let mockAccountingManager: any;
    let mockBankingManager: any;
    let mockFilesManager: any;
    let mockCompanyManager: any;
    let mockPageManager: any;

    function createMocks(companyType: companies.CompanyProtoRow.CompanyType) {
        mockAccountingManager = {
            getAccounts: vi.fn().mockResolvedValue(baseAccounts),
            getTransactions: vi.fn().mockResolvedValue(baseTransactions),
            getInitialBalance: vi.fn().mockResolvedValue(null),
        };
        mockBankingManager = {
            getAccounts: vi.fn().mockResolvedValue(baseBankAccounts),
        };
        mockFilesManager = {
            getUnassignedFiles: vi.fn().mockResolvedValue(baseFiles),
        };
        mockCompanyManager = {
            getCompanyId: vi.fn().mockReturnValue("42"),
            getCompanyDetails: vi.fn().mockReturnValue({
                id: 42,
                name: "Testbolaget",
                companyType,
            }),
            getAccountingManager: vi.fn().mockReturnValue(mockAccountingManager),
            getBankingManager: vi.fn().mockReturnValue(mockBankingManager),
            getFilesManager: vi.fn().mockReturnValue(mockFilesManager),
        };
        mockPageManager = {
            showPanel: vi.fn().mockResolvedValue(undefined),
        };
    }

    beforeEach(() => {
        document.body.innerHTML = `<div id="company-summary-panel"></div>`;
        createMocks(companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_INCORPORATED);
    });

    it("renders all three cards for a corporation including Skattekonto 1630 and YoY badges", async () => {
        const page = new CompanySummaryPage(mockCompanyManager, mockPageManager, () => fixedNow);
        await page.init();
        await page.refresh();

        const pnlCard = document.querySelector("#summary-pnl-card")!;
        const inboxCard = document.querySelector("#summary-inbox-card")!;
        const bankCard = document.querySelector("#summary-bank-card")!;

        // PnL defaults to YTD with YoY % badges
        const select = pnlCard.querySelector("#summary-pnl-period-select") as HTMLSelectElement;
        expect(select.value).toBe(PERIOD_YTD);
        // 2026 YTD revenue = 2000 vs 2025 YTD = 1000 => +100%
        expect(pnlCard.textContent).toContain("+100%");
        // 2026 YTD operating costs = 400 vs 2025 YTD = 500 => -20% (inverted: green)
        const costBadge = Array.from(pnlCard.querySelectorAll(".summary-delta-badge")).find(
            el => el.textContent === "-20%"
        );
        expect(costBadge?.classList.contains("summary-delta-positive")).toBe(true);

        // Inbox shows 2 unassigned files, 2 unassociated bank txs (including 1630 for corp), and 2 stale accounts in red
        expect(inboxCard.textContent).toContain("2");
        expect(inboxCard.querySelector(".summary-status-badge.danger")).toBeTruthy();
        expect(inboxCard.querySelectorAll(".summary-stale-account-item").length).toBe(2);
        expect(inboxCard.querySelectorAll(".summary-stale-account-date.text-negative").length).toBe(2);

        // Bank Balances shows booked ledger balances and separate Skattekonto section
        expect(bankCard.querySelector(".summary-skattekonto-section")).toBeTruthy();
        expect(bankCard.querySelector(".summary-skattekonto-section")?.textContent).toContain("1630");
        expect(bankCard.textContent).toContain("Affärskonto");
        expect(bankCard.textContent).toContain("Sparkonto");
    });

    it("omits Skattekonto 1630 for sole proprietorships in both Bank Balances and Inbox statement warnings", async () => {
        createMocks(companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_PRIVATE);
        const page = new CompanySummaryPage(mockCompanyManager, mockPageManager, () => fixedNow);
        await page.init();
        await page.refresh();

        const inboxCard = document.querySelector("#summary-inbox-card")!;
        const bankCard = document.querySelector("#summary-bank-card")!;

        expect(bankCard.querySelector(".summary-skattekonto-section")).toBeNull();
        expect(bankCard.textContent).not.toContain("1630");
        // Only Sparkonto (1940) is stale for sole prop, not Skattekonto (1630)
        const staleItems = inboxCard.querySelectorAll(".summary-stale-account-item");
        expect(staleItems.length).toBe(1);
        expect(staleItems[0].textContent).toContain("Sparkonto");
        // Only 1 unassociated bank tx (1930), not 1630's
        const countBadges = inboxCard.querySelectorAll(".summary-count-badge");
        expect(countBadges[0].textContent).toBe("2"); // files
        expect(countBadges[1].textContent).toBe("1"); // bank tx excluding 1630
    });

    it("updates PnL values and hides YoY badges when switching to quarter or month", async () => {
        const page = new CompanySummaryPage(mockCompanyManager, mockPageManager, () => fixedNow);
        await page.init();
        await page.refresh();

        const select = document.querySelector("#summary-pnl-period-select") as HTMLSelectElement;
        const pnlCard = document.querySelector("#summary-pnl-card")!;
        expect(pnlCard.querySelectorAll(".summary-delta-badge").length).toBeGreaterThan(0);

        select.value = PERIOD_MONTH;
        select.dispatchEvent(new Event("change"));
        expect(pnlCard.querySelectorAll(".summary-delta-badge").length).toBe(0);
        expect(pnlCard.querySelector("#summary-pnl-period-subtitle")?.textContent).toBe("2026-12-01 – 2026-12-25");

        select.value = PERIOD_QUARTER;
        select.dispatchEvent(new Event("change"));
        expect(pnlCard.querySelectorAll(".summary-delta-badge").length).toBe(0);
        expect(pnlCard.querySelector("#summary-pnl-period-subtitle")?.textContent).toBe("2026-10-01 – 2026-12-25");
    });

    it("navigates to full panels when card links are clicked", async () => {
        const page = new CompanySummaryPage(mockCompanyManager, mockPageManager, () => fixedNow);
        await page.init();
        await page.refresh();

        const targets = [PANEL_PNL, PANEL_INBOX, PANEL_BALANCE_SHEET, PANEL_BANK_ACCOUNTS];
        for (const target of targets) {
            const link = document.querySelector(`.summary-card-link[data-target-panel="${target}"]`) as HTMLAnchorElement;
            expect(link).toBeTruthy();
            link.click();
            expect(mockPageManager.showPanel).toHaveBeenCalledWith(target);
        }
    });

    it("escapes HTML in dynamic account names to prevent XSS", async () => {
        mockBankingManager.getAccounts.mockResolvedValue([
            {
                accountId: 1,
                bankName: "<img src=x onerror=alert(1)>",
                accountName: "<script>alert('xss')</script>",
                accountingAccountNumber: 1930,
                lastStatementImportedAtUnixMs: 0,
                transactions: [],
            },
        ]);

        const page = new CompanySummaryPage(mockCompanyManager, mockPageManager, () => fixedNow);
        await page.init();
        await page.refresh();

        expect(document.querySelector("#company-summary-panel script")).toBeNull();
        expect(document.querySelector("#company-summary-panel img")).toBeNull();
        expect(document.querySelector("#summary-bank-card")?.innerHTML).toContain("&lt;script&gt;");
    });

    it("keeps PnL and Bank Balances rendered when files loading fails", async () => {
        const consoleErrorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
        mockFilesManager.getUnassignedFiles.mockRejectedValue(new Error("boom"));

        const page = new CompanySummaryPage(mockCompanyManager, mockPageManager, () => fixedNow);
        await page.init();
        await page.refresh();

        expect(document.querySelector("#summary-inbox-body")?.querySelector(".summary-error")).toBeTruthy();
        expect(document.querySelector("#summary-pnl-body")?.querySelector(".summary-metrics-list")).toBeTruthy();
        expect(document.querySelector("#summary-bank-body")?.querySelector(".summary-bank-list")).toBeTruthy();

        consoleErrorSpy.mockRestore();
    });
});
