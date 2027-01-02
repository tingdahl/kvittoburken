import { describe, it, expect, vi, beforeEach } from "vitest";
import { BalanceSheetPage } from "./balance_sheet_page.js";
import { accounting } from "../../../proto/compiled_proto.js";

describe("BalanceSheetPage", () => {
    const currentYear = new Date().getFullYear();
    const nextYear = currentYear + 1;

    const mockAccounts: accounting.IAccountProto[] = [
        { number: 1930, name: "Företagskonto" },
        { number: 3010, name: "Försäljning" }
    ];

    const mockTransactions: accounting.ITransactionRowProto[] = [
        {
            transactionId: 1,
            dateId: nextYear * 10000 + 115,
            columns: {
                1930: 250000,
                3010: -250000
            }
        }
    ];

    let mockAccountingManager: any;
    let page: BalanceSheetPage;

    beforeEach(() => {
        document.body.innerHTML = `<div id="balance-sheet-panel"></div>`;

        mockAccountingManager = {
            getAccounts: vi.fn().mockResolvedValue(mockAccounts),
            getTransactions: vi.fn().mockResolvedValue(mockTransactions),
            getInitialBalance: vi.fn().mockResolvedValue(null)
        };

        page = new BalanceSheetPage(mockAccountingManager);
    });

    it("allows switching from an empty current year to a year with data and back", async () => {
        await page.init();
        await page.refresh();

        const yearSelect = document.querySelector("#bs-year-select") as HTMLSelectElement;
        const subtitle = document.querySelector("#bs-date-subtitle") as HTMLElement;
        const reportBody = document.querySelector("#bs-report-body") as HTMLElement;
        const toggleAllBtn = document.querySelector("#bs-toggle-expand-all") as HTMLButtonElement;

        expect(yearSelect.value).toBe(String(currentYear));
        expect(reportBody.querySelector(".inbox-empty-state")).toBeTruthy();
        expect(toggleAllBtn.onclick).toBeNull();

        yearSelect.value = String(nextYear);
        yearSelect.dispatchEvent(new Event("change"));

        await vi.waitFor(() => {
            expect(subtitle.textContent).toContain(`${nextYear}-12-31`);
            const card = reportBody.querySelector(".financial-report-card");
            expect(card).toBeTruthy();
            expect(card?.textContent).toMatch(/2[\s\u00a0]500/);
        });
        expect(toggleAllBtn.onclick).toBeTypeOf("function");

        yearSelect.value = String(currentYear);
        yearSelect.dispatchEvent(new Event("change"));

        await vi.waitFor(() => {
            expect(reportBody.querySelector(".inbox-empty-state")).toBeTruthy();
        });
        expect(toggleAllBtn.onclick).toBeNull();
    });
});
