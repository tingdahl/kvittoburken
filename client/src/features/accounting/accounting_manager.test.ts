import { describe, it, expect, vi, beforeEach } from "vitest";
import { AccountingManager } from "./accounting_manager.js";
import { accounting, companies } from "../../proto/compiled_proto.js";

describe("AccountingManager Sparse Account Merging", () => {
    let mockCompanyManager: any;
    let accountingManager: AccountingManager;

    beforeEach(() => {
        mockCompanyManager = {
            getCompanyId: vi.fn().mockReturnValue("123"),
            getCompanyDetails: vi.fn().mockReturnValue({
                id: 123,
                companyType: companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_INCORPORATED,
            }),
            setAuthorizationHeaders: vi.fn().mockImplementation(async (h: Record<string, string>) => h),
        };
        accountingManager = new AccountingManager(mockCompanyManager);
    });

    it("returns default BAS accounts when company doc has empty accounts", async () => {
        // Mock getAccounting returning empty accounts array
        vi.spyOn(accountingManager, "getAccounting").mockResolvedValue({
            accounts: [],
            transactions: [],
        } as any);

        const accounts = await accountingManager.getAccounts();
        expect(accounts.length).toBeGreaterThan(100);

        // Account 1930 should exist with standard BAS name and description
        const acc1930 = accounts.find(a => a.number === 1930);
        expect(acc1930).toBeDefined();
        expect(acc1930?.name).toBe("Företagskonto / Checkräkningskonto");
        expect(acc1930?.disabled).toBe(false);
        expect(acc1930?.standardAccount).toBe(true);

        // Account 2614 should also exist
        const acc2614 = accounts.find(a => a.number === 2614);
        expect(acc2614).toBeDefined();
        expect(acc2614?.name).toContain("Utgående moms omvänd skattskyldighet");
    });

    it("substitutes overridden name while preserving default description and status", async () => {
        // Company has a sparse override renaming 1930
        vi.spyOn(accountingManager, "getAccounting").mockResolvedValue({
            accounts: [
                {
                    number: 1930,
                    name: "Handelsbanken Företagskonto",
                    // description omitted / empty
                    disabled: false,
                    standardAccount: true,
                },
            ],
        } as any);

        const accounts = await accountingManager.getAccounts();
        const acc1930 = accounts.find(a => a.number === 1930);

        expect(acc1930).toBeDefined();
        expect(acc1930?.name).toBe("Handelsbanken Företagskonto"); // overridden
        expect(acc1930?.description).toBe("Huvudsakligt bankkonto för rörelsen"); // default inherited
        expect(acc1930?.disabled).toBe(false);
        expect(acc1930?.standardAccount).toBe(true);
    });

    it("substitutes disabled flag while preserving default texts", async () => {
        // Company has a sparse override disabling 1910 without saving texts
        vi.spyOn(accountingManager, "getAccounting").mockResolvedValue({
            accounts: [
                {
                    number: 1910,
                    disabled: true,
                    standardAccount: true,
                },
            ],
        } as any);

        const accounts = await accountingManager.getAccounts();
        const acc1910 = accounts.find(a => a.number === 1910);

        expect(acc1910).toBeDefined();
        expect(acc1910?.name).toBe("Kassa"); // default inherited
        expect(acc1910?.disabled).toBe(true); // overridden
        expect(acc1910?.standardAccount).toBe(true);
    });

    it("includes custom accounts not in standard BAS", async () => {
        vi.spyOn(accountingManager, "getAccounting").mockResolvedValue({
            accounts: [
                {
                    number: 1932,
                    name: "Handelsbanken Skattekonto",
                    description: "Mitt anpassade konto",
                    disabled: false,
                    standardAccount: false,
                },
            ],
        } as any);

        const accounts = await accountingManager.getAccounts();
        const acc1932 = accounts.find(a => a.number === 1932);

        expect(acc1932).toBeDefined();
        expect(acc1932?.name).toBe("Handelsbanken Skattekonto");
        expect(acc1932?.standardAccount).toBe(false);
    });

    it("filters default accounts according to company type (incorporated vs sole proprietor)", async () => {
        // 1. Incorporated (AB)
        vi.spyOn(accountingManager, "getAccounting").mockResolvedValue({ accounts: [] } as any);
        mockCompanyManager.getCompanyDetails.mockReturnValue({
            id: 123,
            companyType: companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_INCORPORATED,
        });

        let accounts = await accountingManager.getAccounts();
        expect(accounts.some(a => a.number === 2081)).toBe(true); // Aktiekapital exists for AB
        expect(accounts.some(a => a.number === 2013)).toBe(false); // Eget kapital 2013 does not exist for AB

        // 2. Sole Proprietor (Enskild Firma)
        mockCompanyManager.getCompanyDetails.mockReturnValue({
            id: 123,
            companyType: companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_PRIVATE,
        });

        accounts = await accountingManager.getAccounts();
        expect(accounts.some(a => a.number === 2081)).toBe(false); // Aktiekapital does not exist for EF
        expect(accounts.some(a => a.number === 2013)).toBe(true); // Eget kapital 2013 exists for EF
    });

    it("falls back to full BAS_KONTOPLAN names for cross-type account overrides with empty names", async () => {
        vi.spyOn(accountingManager, "getAccounting").mockResolvedValue({
            accounts: [
                { number: 2081, name: "", disabled: false, standardAccount: true },
                { number: 2091, name: "", disabled: false, standardAccount: true },
            ],
        } as any);
        mockCompanyManager.getCompanyDetails.mockReturnValue({
            id: 123,
            companyType: companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_PRIVATE,
        });

        const accounts = await accountingManager.getAccounts();
        const acc2081 = accounts.find(a => a.number === 2081);
        const acc2091 = accounts.find(a => a.number === 2091);
        expect(acc2081?.name).toBe("Aktiekapital");
        expect(acc2091?.name).toBe("Balanserad vinst eller förlust");
    });
});
