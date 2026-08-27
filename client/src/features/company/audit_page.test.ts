import { describe, it, expect, vi, beforeEach } from "vitest";
import { AuditPage } from "./audit_page.js";
import { AuditEntry } from "./company_manager.js";

describe("AuditPage", () => {
    let mockCompanyManager: any;
    let page: AuditPage;

    const mockEntries: AuditEntry[] = [
        {
            id: "event-1",
            timestamp_unix_ms: 1772186400000, // 2026-02-27
            timestamp_formatted: "2026-02-27 10:00:00 CET",
            user_id: "user-123",
            user_email: "anna@example.com",
            user_name: "Anna Andersson",
            oidc_issuer: "https://accounts.google.com",
            ip_address: "192.168.1.50",
            user_agent: "Mozilla/5.0 Chrome/120.0",
            trace_id: "trace-abc-123",
            session_id: "session-xyz-789",
            module: "ACCOUNTING",
            action: "TRANSACTION_CREATE",
            human_summary: "Created transaction #20260001 (Inköp material, 1500.00 SEK)",
            technical_details: {
                transaction_id: "20260001",
                description: "Inköp material",
                total_amount: "150000"
            }
        },
        {
            id: "event-2",
            timestamp_unix_ms: 1740650400000, // 2025-02-27
            timestamp_formatted: "2025-02-27 10:00:00 CET",
            user_id: "user-456",
            user_email: "erik@example.com",
            user_name: "Erik Svensson",
            ip_address: "10.0.0.5",
            module: "BANKING",
            action: "BANK_ACCOUNT_CREATE",
            human_summary: "Added bank account Företagskonto (Handelsbanken, 1930)",
            technical_details: {
                account_id: "1",
                bank_name: "Handelsbanken"
            }
        }
    ];

    beforeEach(() => {
        document.body.innerHTML = `
            <div id="audit-panel"></div>
        `;

        mockCompanyManager = {
            getCompanyId: vi.fn().mockReturnValue("comp-100"),
            getCompanyDetails: vi.fn().mockReturnValue({ name: "Testbolaget AB" }),
            getAuditLogs: vi.fn().mockResolvedValue(mockEntries)
        };

        page = new AuditPage(mockCompanyManager);
    });

    it("renders audit log entries in functional mode by default", async () => {
        await page.init();
        await page.refresh();

        const panel = document.getElementById("audit-panel");
        expect(panel).toBeTruthy();

        // Check header and controls
        expect(panel?.querySelector(".audit-header-row")).toBeTruthy();
        expect(panel?.querySelector("#audit-year-select")).toBeTruthy();
        const slider = panel?.querySelector("#audit-mode-slider") as HTMLInputElement;
        expect(slider).toBeTruthy();
        expect(slider.checked).toBe(false); // Functional by default

        // Check functional view content
        const cards = panel?.querySelectorAll(".audit-functional-card");
        expect(cards?.length).toBe(2);

        expect(panel?.innerHTML).toContain("Created transaction");
        expect(panel?.innerHTML).toContain("Anna Andersson");
        expect(panel?.innerHTML).toContain("Bokföring");
        expect(panel?.innerHTML).toContain("Skapa verifikation");
        expect(panel?.innerHTML).toContain("badge-accounting");
    });

    it("toggles to technical mode and displays full JSON stream", async () => {
        await page.init();
        await page.refresh();

        const slider = document.getElementById("audit-mode-slider") as HTMLInputElement;
        slider.checked = true;
        slider.dispatchEvent(new Event("change"));

        const jsonPre = document.querySelector(".audit-full-json-pre");
        expect(jsonPre).toBeTruthy();

        // Technical details checks in JSON
        expect(jsonPre?.textContent).toContain("192.168.1.50");
        expect(jsonPre?.textContent).toContain("trace-abc-123");
        expect(jsonPre?.textContent).toContain("session-xyz-789");
        expect(jsonPre?.textContent).toContain("Mozilla/5.0 Chrome/120.0");
        expect(jsonPre?.textContent).toContain("transaction_id");
    });

    it("filters entries by year selector", async () => {
        await page.init();
        await page.refresh();

        const yearSelect = document.getElementById("audit-year-select") as HTMLSelectElement;
        expect(yearSelect).toBeTruthy();

        // Select 2026
        yearSelect.value = "2026";
        yearSelect.dispatchEvent(new Event("change"));

        let cards = document.querySelectorAll(".audit-card");
        expect(cards.length).toBe(1);
        expect(document.body.innerHTML).toContain("event-1");
        expect(document.body.innerHTML).not.toContain("event-2");

        // Select 2025
        yearSelect.value = "2025";
        yearSelect.dispatchEvent(new Event("change"));

        cards = document.querySelectorAll(".audit-card");
        expect(cards.length).toBe(1);
        expect(document.body.innerHTML).toContain("event-2");
        expect(document.body.innerHTML).not.toContain("event-1");

        // Select All Years (0)
        yearSelect.value = "0";
        yearSelect.dispatchEvent(new Event("change"));

        cards = document.querySelectorAll(".audit-card");
        expect(cards.length).toBe(2);
    });

    it("filters entries by search query", async () => {
        await page.init();
        await page.refresh();

        const searchInput = document.getElementById("audit-search-input") as HTMLInputElement;
        searchInput.value = "Handelsbanken";
        searchInput.dispatchEvent(new Event("input"));

        const cards = document.querySelectorAll(".audit-card");
        expect(cards.length).toBe(1);
        expect(document.body.innerHTML).toContain("Added bank account");
    });

    it("filters entries by module pills", async () => {
        await page.init();
        await page.refresh();

        const accountingPill = document.querySelector('.audit-pill[data-module="ACCOUNTING"]') as HTMLElement;
        accountingPill.click();

        let cards = document.querySelectorAll(".audit-card");
        expect(cards.length).toBe(1);
        expect(document.body.innerHTML).toContain("Created transaction");
    });

    it("downloads audit log as TXT in functional mode and JSON in technical mode with timestamp in filename", async () => {
        await page.init();
        await page.refresh();

        let downloadedFilename = "";
        let downloadedBlobType = "";

        const origCreateObjectURL = URL.createObjectURL;
        const origRevokeObjectURL = URL.revokeObjectURL;
        URL.createObjectURL = vi.fn((blob: Blob) => {
            downloadedBlobType = blob.type;
            return "blob:mock-url";
        });
        URL.revokeObjectURL = vi.fn();

        const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
            downloadedFilename = this.download;
        });

        // 1. Download in functional mode
        const downloadBtn = document.getElementById("audit-download-btn") as HTMLButtonElement;
        expect(downloadBtn).toBeTruthy();
        downloadBtn.click();

        expect(downloadedFilename).toMatch(/^revisionslogg_comp-100_all_\d{8}_\d{6}\.txt$/);
        expect(downloadedBlobType).toBe("text/plain;charset=utf-8");

        // 2. Switch to technical mode and download
        const slider = document.getElementById("audit-mode-slider") as HTMLInputElement;
        slider.checked = true;
        slider.dispatchEvent(new Event("change"));

        downloadBtn.click();
        expect(downloadedFilename).toMatch(/^audit_log_comp-100_all_\d{8}_\d{6}\.json$/);
        expect(downloadedBlobType).toBe("application/json;charset=utf-8");

        // Restore mocks
        URL.createObjectURL = origCreateObjectURL;
        URL.revokeObjectURL = origRevokeObjectURL;
        clickSpy.mockRestore();
    });
});

