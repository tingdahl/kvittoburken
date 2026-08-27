import { describe, it, expect, vi } from "vitest";
import {
    SieHandler,
    escapeSieString,
    formatSieAmount,
    parseSieAmount,
    SIE_TAG_FLAGGA,
    SIE_TAG_PROGRAM,
    SIE_TAG_FORMAT,
    SIE_TAG_GEN,
    SIE_TAG_SIETYP,
    SIE_TAG_FNAMN,
    SIE_TAG_ORGNR,
    SIE_TAG_VALUTA,
    SIE_TAG_RAR,
    SIE_TAG_KONTO,
    SIE_TAG_IB,
    SIE_TAG_VER,
    SIE_TAG_TRANS
} from "./sie.js";
import { accounting, companies } from "../../proto/compiled_proto.js";

describe("SIE Handler & Utilities", () => {
    describe("String & Amount Helpers", () => {
        it("escapes quotes and newlines in text", () => {
            expect(escapeSieString('Företag "Test" AB\nNy rad')).toBe('Företag \\"Test\\" AB Ny rad');
            expect(escapeSieString(null)).toBe('');
            expect(escapeSieString(undefined)).toBe('');
        });

        it("formats öre amounts into 2-decimal SEK string", () => {
            expect(formatSieAmount(150050)).toBe("1500.50");
            expect(formatSieAmount(-200000)).toBe("-2000.00");
            expect(formatSieAmount(0)).toBe("0.00");
            expect(formatSieAmount(null)).toBe("0.00");
        });

        it("parses decimal string into öre", () => {
            expect(parseSieAmount("1500.50")).toBe(150050);
            expect(parseSieAmount("-2000,00")).toBe(-200000);
            expect(parseSieAmount("0")).toBe(0);
            expect(parseSieAmount("invalid")).toBe(0);
        });
    });

    describe("generateSie4", () => {
        const mockCompany: companies.ICompanyProtoRow = {
            id: 100001,
            name: 'Testbolaget AB',
            legalId: '556123-4567',
            currency: 'SEK'
        };

        const mockAccounting: accounting.IAccountingProto = {
            accounts: [
                { number: 1930, name: 'Företagskonto' },
                { number: 2640, name: 'Ingående moms' },
                { number: 5010, name: 'Lokalhyra' }
            ],
            initialBalance: {
                transactionId: 0,
                dateId: 20260101,
                columns: {
                    1930: 5000000 // 50,000.00 SEK
                }
            },
            transactions: [
                {
                    transactionId: 20260001,
                    dateId: 20260115,
                    title: 'Hyra januari "kontor"',
                    columns: {
                        1930: -1000000, // -10,000.00
                        5010: 800000,   // 8,000.00
                        2640: 200000    // 2,000.00
                    }
                },
                {
                    transactionId: 20250001,
                    dateId: 20251215,
                    title: 'Föregående års transaktion',
                    columns: {
                        1930: -50000,
                        5010: 50000
                    }
                }
            ]
        };

        it("generates a valid SIE4 file filtered by year", () => {
            const sieText = SieHandler.generateSie4(mockAccounting, mockCompany, { year: 2026 });

            // Check header records
            expect(sieText).toContain(`${SIE_TAG_FLAGGA} 0`);
            expect(sieText).toContain(`${SIE_TAG_PROGRAM} "Kvittoburken" 1.0`);
            expect(sieText).toContain(`${SIE_TAG_FORMAT} PC8`);
            expect(sieText).toContain(`${SIE_TAG_SIETYP} 4`);
            expect(sieText).toContain(`${SIE_TAG_FNAMN} "Testbolaget AB"`);
            expect(sieText).toContain(`${SIE_TAG_ORGNR} "556123-4567"`);
            expect(sieText).toContain(`${SIE_TAG_VALUTA} SEK`);
            expect(sieText).toContain(`${SIE_TAG_RAR} 0 20260101 20261231`);

            // Check Chart of Accounts
            expect(sieText).toContain(`${SIE_TAG_KONTO} 1930 "Företagskonto"`);
            expect(sieText).toContain(`${SIE_TAG_KONTO} 2640 "Ingående moms"`);
            expect(sieText).toContain(`${SIE_TAG_KONTO} 5010 "Lokalhyra"`);

            // Check Initial Balances
            expect(sieText).toContain(`${SIE_TAG_IB} 0 1930 50000.00`);

            // Check 2026 Verification included
            expect(sieText).toContain(`${SIE_TAG_VER} "A" 20260001 20260115 "Hyra januari \\"kontor\\""`);
            expect(sieText).toContain(`${SIE_TAG_TRANS} 1930 {} -10000.00`);
            expect(sieText).toContain(`${SIE_TAG_TRANS} 2640 {} 2000.00`);
            expect(sieText).toContain(`${SIE_TAG_TRANS} 5010 {} 8000.00`);

            // Check 2025 Verification excluded when year is 2026
            expect(sieText).not.toContain("20250001");
            expect(sieText).not.toContain("Föregående års transaktion");
        });

        it("includes all years when year option is 0 or omitted", () => {
            const sieText = SieHandler.generateSie4(mockAccounting, mockCompany, { year: 0 });

            expect(sieText).toContain(`${SIE_TAG_RAR} 0 20250101 20261231`);
            expect(sieText).toContain("20260001");
            expect(sieText).toContain("20250001");
            expect(sieText).toContain("Föregående års transaktion");
        });
    });

    describe("Download trigger", () => {
        it("triggers browser download with formatted filename", () => {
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

            SieHandler.downloadSie4("#FLAGGA 0\r\n", "100001", 2026);

            expect(downloadedFilename).toMatch(/^sie4_100001_2026_\d{8}_\d{6}\.se$/);
            expect(downloadedBlobType).toBe("text/plain;charset=utf-8");

            URL.createObjectURL = origCreateObjectURL;
            URL.revokeObjectURL = origRevokeObjectURL;
            clickSpy.mockRestore();
        });
    });
});
