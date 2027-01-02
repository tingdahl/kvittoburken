import { describe, it, expect, vi, beforeEach } from "vitest";
import { PnLPage } from "./pnl_page.js";
import { accounting } from "../../../proto/compiled_proto.js";

describe("PnLPage", () => {
    const currentYear = new Date().getFullYear();
    const previousYear = currentYear - 1;

    const mockAccounts: accounting.IAccountProto[] = [
        { number: 1930, name: "Företagskonto" },
        { number: 3010, name: "Försäljning" }
    ];

    const mockTransactions: accounting.ITransactionRowProto[] = [
        {
            transactionId: 1,
            dateId: previousYear * 10000 + 701,
            columns: {
                1930: 250000,
                3010: -250000
            }
        }
    ];

    let mockAccountingManager: any;
    let page: PnLPage;

    beforeEach(() => {
        document.body.innerHTML = `<div id="pnl-sheet-panel"></div>`;

        mockAccountingManager = {
            getAccounts: vi.fn().mockResolvedValue(mockAccounts),
            getTransactions: vi.fn().mockResolvedValue(mockTransactions)
        };

        page = new PnLPage(mockAccountingManager);
    });

    it("allows switching from an empty current year to a year with data and back", async () => {
        await page.init();
        await page.refresh();

        const yearSelect = document.querySelector("#pnl-year-select") as HTMLSelectElement;
        const subtitle = document.querySelector("#pnl-date-subtitle") as HTMLElement;
        const reportBody = document.querySelector("#pnl-report-body") as HTMLElement;
        const toggleAllBtn = document.querySelector("#pnl-toggle-expand-all") as HTMLButtonElement;

        expect(yearSelect.value).toBe(String(currentYear));
        expect(subtitle.textContent).toContain(`${currentYear}-01-01`);
        expect(reportBody.querySelector(".inbox-empty-state")).toBeTruthy();
        expect(toggleAllBtn.onclick).toBeNull();

        yearSelect.value = String(previousYear);
        yearSelect.dispatchEvent(new Event("change"));

        await vi.waitFor(() => {
            expect(subtitle.textContent).toContain(`${previousYear}-01-01 – ${previousYear}-12-31`);
            const card = reportBody.querySelector(".financial-report-card");
            expect(card).toBeTruthy();
            expect(card?.textContent).toMatch(/2[\s\u00a0]500/);
        });
        expect(toggleAllBtn.onclick).toBeTypeOf("function");

        yearSelect.value = String(currentYear);
        yearSelect.dispatchEvent(new Event("change"));

        await vi.waitFor(() => {
            expect(subtitle.textContent).toContain(`${currentYear}-01-01`);
            expect(reportBody.querySelector(".inbox-empty-state")).toBeTruthy();
        });
        expect(toggleAllBtn.onclick).toBeNull();
    });
});
