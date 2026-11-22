import { describe, it, expect, vi } from "vitest";
import fs from "node:fs";
import path from "node:path";
import {
    SieHandler,
    decodeSieBytes,
    tokenizeSieLine,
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
import type { AccountingManager } from "./accounting_manager.js";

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

    describe("SIE4 Parsing & CP437 Decoding", () => {
        it("decodes CP437 Swedish characters (åäöÅÄÖ) and UTF-8 seamlessly", () => {
            // CP437: F=0x46, ö=0x94, r=0x72, e=0x65, t=0x74, a=0x61, g=0x67, ' '=0x20, Å=0x8F, Ä=0x8E, Ö=0x99, å=0x86, ä=0x84
            const cp437Bytes = new Uint8Array([0x46, 0x94, 0x72, 0x65, 0x74, 0x61, 0x67, 0x20, 0x8F, 0x8E, 0x99, 0x86, 0x84]);
            expect(decodeSieBytes(cp437Bytes)).toBe("Företag ÅÄÖåä");

            const utf8Bytes = new TextEncoder().encode("Företag ÅÄÖåäö");
            expect(decodeSieBytes(utf8Bytes)).toBe("Företag ÅÄÖåäö");

            const utf8Bom = new Uint8Array([0xEF, 0xBB, 0xBF, ...utf8Bytes]);
            expect(decodeSieBytes(utf8Bom)).toBe("Företag ÅÄÖåäö");
        });

        it("tokenizes quoted strings with escapes, braces, and unquoted fields", () => {
            expect(tokenizeSieLine('#VER "V" "1" 20240101 "Faktura \\"AB\\" #1" 20240102')).toEqual([
                '#VER', 'V', '1', '20240101', 'Faktura "AB" #1', '20240102'
            ]);
            expect(tokenizeSieLine('    #TRANS 1930 {1 "proj"} -1250.50 20240101 "Bank"')).toEqual([
                '#TRANS', '1930', '{1 "proj"}', '-1250.50', '20240101', 'Bank'
            ]);
        });

        it("round-trips generateSie4 -> parseSie4", () => {
            const mockCompany: companies.ICompanyProtoRow = {
                id: 1,
                name: 'Åkeri & Gräv AB',
                legalId: '556123-4567',
                currency: 'SEK',
            };
            const mockAccounting: accounting.IAccountingProto = {
                accounts: [
                    { number: 1930, name: 'Företagskonto' },
                    { number: 2081, name: 'Aktiekapital' },
                    { number: 5010, name: 'Lokalhyra' },
                ],
                initialBalance: {
                    transactionId: 0,
                    dateId: 0,
                    columns: { 1930: 2500000, 2081: -2500000 },
                },
                transactions: [
                    {
                        transactionId: 20260001,
                        dateId: 20260210,
                        description: 'Hyra "kontor"',
                        columns: { 1930: -100000, 5010: 100000 },
                    },
                ],
            };

            const sieText = SieHandler.generateSie4(mockAccounting, mockCompany, { year: 2026 });
            const parsed = SieHandler.parseSie4(sieText);

            expect(parsed.companyName).toBe('Åkeri & Gräv AB');
            expect(parsed.organizationNumber).toBe('556123-4567');
            expect(parsed.currency).toBe('SEK');
            expect(parsed.sieType).toBe(4);
            expect(parsed.financialYears).toEqual([{ yearIndex: 0, startDate: 20260101, endDate: 20261231 }]);
            expect(parsed.initialBalances).toEqual([
                { accountNumber: 1930, amount: 2500000 },
                { accountNumber: 2081, amount: -2500000 },
            ]);
            expect(parsed.verifications).toHaveLength(1);
            expect(parsed.verifications[0].description).toBe('Hyra "kontor"');
            expect(parsed.verifications[0].dateId).toBe(20260210);
            expect(parsed.verifications[0].rows).toEqual([
                { accountNumber: 1930, amount: -100000 },
                { accountNumber: 5010, amount: 100000 },
            ]);
        });

        it("sums duplicate accounts in #VER, ignores #BTRANS, and rejects unbalanced verifications", () => {
            const validSie = [
                '#FLAGGA 0',
                '#SIETYP 4',
                '#VER "V" "1" 20250301 "Sammanlagt"',
                '{',
                '  #TRANS 1930 {} -100.00',
                '  #TRANS 1930 {} -50.00',
                '  #BTRANS 1930 {} -999.00',
                '  #TRANS 5010 {} 150.00',
                '}',
            ].join('\n');

            const parsed = SieHandler.parseSie4(validSie);
            expect(parsed.verifications).toHaveLength(1);
            expect(parsed.verifications[0].rows).toEqual([
                { accountNumber: 1930, amount: -15000 },
                { accountNumber: 5010, amount: 15000 },
            ]);

            const unbalancedSie = [
                '#FLAGGA 0',
                '#SIETYP 4',
                '#VER "V" "1" 20250301 "Obalanserad"',
                '{',
                '  #TRANS 1930 {} -100.00',
                '  #TRANS 5010 {} 99.00',
                '}',
            ].join('\n');

            expect(() => SieHandler.parseSie4(unbalancedSie)).toThrow(/not balanced/i);
        });
    });

    describe("planImport, simulatePlan & executeImport", () => {
        const sie2023 = SieHandler.parseSie4([
            '#FLAGGA 0',
            '#SIETYP 4',
            '#RAR 0 20230527 20231231',
            '#KONTO 1930 "Företagskonto"',
            '#KONTO 2081 "Aktiekapital"',
            '#KONTO 9999 "Specialkonto"',
            '#VER "V" "1" 20230530 "Aktiekapital"',
            '{',
            '  #TRANS 1930 {} 25000.00',
            '  #TRANS 2081 {} -25000.00',
            '}',
        ].join('\n'));

        const sie2024 = SieHandler.parseSie4([
            '#FLAGGA 0',
            '#SIETYP 4',
            '#RAR 0 20240101 20241231',
            '#IB 0 1930 25000.00',
            '#IB 0 2081 -25000.00',
            '#KONTO 1930 "Företagskonto"',
            '#KONTO 6570 "Bankkostnader"',
            '#VER "V" "1" 20240201 "Bankavgift"',
            '{',
            '  #TRANS 1930 {} -100.00',
            '  #TRANS 6570 {} 100.00',
            '}',
        ].join('\n'));

        const baseAccounts: accounting.IAccountProto[] = [
            { number: 1930, name: 'Företagskonto', disabled: false, standardAccount: true },
            { number: 2081, name: 'Aktiekapital', disabled: false, standardAccount: true },
            { number: 6570, name: 'Bankkostnader', disabled: true, standardAccount: true },
        ];

        it("replaces only the target period, preserves other years, and cross-checks #IB 0", () => {
            const existingState: accounting.IAccountingProto = {
                initialBalance: null,
                transactions: [
                    { transactionId: 20230001, dateId: 20230530, description: 'Aktiekapital', columns: { 1930: 2500000, 2081: -2500000 } },
                    { transactionId: 20240001, dateId: 20240115, description: 'Gammal 2024', columns: { 1930: -5000, 6570: 5000 } },
                    // Already cancelled pair in 2024 should NOT be scheduled for delete
                    { transactionId: 20240002, dateId: 20240120, description: 'Makulerad', columns: { 1930: -1000, 6570: 1000 } },
                    { transactionId: 20240003, dateId: 20240120, description: 'Makulering', cancelsTransactionId: 20240002, columns: { 1930: 1000, 6570: -1000 } },
                    { transactionId: 20250001, dateId: 20250110, description: 'Framtida 2025', columns: { 1930: -2000, 6570: 2000 } },
                ],
            };

            const plan = SieHandler.planImport(sie2024, existingState, baseAccounts, 'replace_period');
            expect(plan.activeTransactionsToDelete.map(t => t.transactionId)).toEqual([20240001]);
            expect(plan.willUpdateInitialBalance).toBe(false);
            expect(plan.balanceDiffs).toEqual([]);
            expect(plan.accountsToEnable.map(a => a.number)).toEqual([6570]);
            expect(plan.accountsToCreate).toEqual([]);
            expect(plan.lockedConflict).toBe(false);
        });

        it("reports #IB 0 mismatch when prior year balances do not match", () => {
            const existingState: accounting.IAccountingProto = {
                initialBalance: null,
                transactions: [
                    { transactionId: 20230001, dateId: 20230530, description: 'Aktiekapital', columns: { 1930: 2000000, 2081: -2000000 } },
                ],
            };

            const plan = SieHandler.planImport(sie2024, existingState, baseAccounts, 'replace_period');
            expect(plan.balanceDiffs).toEqual([
                { accountNumber: 1930, expectedAmount: 2000000, sieAmount: 2500000, diffAmount: 500000 },
                { accountNumber: 2081, expectedAmount: -2000000, sieAmount: -2500000, diffAmount: -500000 },
            ]);
        });

        it("sets initial balance when importing into an empty ledger and flags locked conflicts", () => {
            const emptyState: accounting.IAccountingProto = { transactions: [] };
            const plan = SieHandler.planImport(sie2024, emptyState, baseAccounts, 'replace_period');
            expect(plan.willUpdateInitialBalance).toBe(true);
            expect(plan.initialBalanceColumns).toEqual({ 1930: 2500000, 2081: -2500000 });

            const lockedState: accounting.IAccountingProto = {
                settings: { lockedUntilDateId: 20240131 },
                transactions: [],
            };
            const lockedPlan = SieHandler.planImport(sie2024, lockedState, baseAccounts, 'replace_period');
            expect(lockedPlan.lockedConflict).toBe(true);
        });

            it("executes import atomically via AccountingManager.importAccounting", async () => {
                const importAccounting = vi.fn().mockResolvedValue({ created_count: 2, replaced_count: 0, accounts_added: 0 });
                const mockManager = { importAccounting } as unknown as AccountingManager;

                const emptyState: accounting.IAccountingProto = { transactions: [] };
                const plan2023 = SieHandler.planImport(sie2023, emptyState, baseAccounts, 'replace_period');
                const after2023 = SieHandler.simulatePlan(emptyState, plan2023);
                const plan2024 = SieHandler.planImport(sie2024, after2023, baseAccounts, 'replace_period');
                expect(plan2024.balanceDiffs).toEqual([]);

                await SieHandler.executeImport([plan2023, plan2024], mockManager);

                expect(importAccounting).toHaveBeenCalledTimes(1);
                const [payload, opts] = importAccounting.mock.calls[0];
                expect(opts).toEqual({ mode: 'replace_period', startDate: 20230527, endDate: 20241231 });
                expect(payload.transactions).toHaveLength(2);
                expect(payload.accounts).toEqual([expect.objectContaining({ number: 6570, disabled: false })]);
                expect(payload.initialBalance).toBeNull();
            });
        });

        const sieTestDir = process.env.SIE_TEST_DIR;
        describe.skipIf(!sieTestDir)("Real-world multi-year SIE4 test suite (SIE_TEST_DIR)", () => {
                it("parses, validates continuity, and executes atomic import for all 5*.se files", async () => {
                    const entries = fs.readdirSync(sieTestDir!)
                        .filter(f => /^5.*\.se$/i.test(f))
                        .sort();
                    expect(entries.length).toBeGreaterThanOrEqual(4);

                    const parsedDocs = entries.map(name => {
                        const raw = fs.readFileSync(path.join(sieTestDir!, name));
                        const doc = SieHandler.parseSie4(new Uint8Array(raw));
                        const period = SieHandler.getDocumentPeriod(doc);
                        return { name, doc, ...period };
                    }).sort((a, b) => a.startDate - b.startDate);

                    let state: accounting.IAccountingProto = { transactions: [] };
                    const accounts: accounting.IAccountProto[] = [];
                    const plans = [];

                    for (const entry of parsedDocs) {
                        const plan = SieHandler.planImport(entry.doc, state, accounts, 'replace_period');
                        expect(plan.lockedConflict).toBe(false);
                        expect(plan.balanceDiffs).toEqual([]);
                        plans.push(plan);
                        state = SieHandler.simulatePlan(state, plan);
                        accounts.push(...plan.accountsToCreate);
                    }

                    const importAccounting = vi.fn().mockResolvedValue({ created_count: 0, replaced_count: 0, accounts_added: 0 });
                    const mockManager = { importAccounting } as unknown as AccountingManager;
                    await SieHandler.executeImport(plans, mockManager);

                    const expectedVerifications = parsedDocs.reduce((s, d) => s + d.doc.verifications.length, 0);
                    expect(importAccounting).toHaveBeenCalledTimes(1);
                    expect(importAccounting.mock.calls[0][0].transactions).toHaveLength(expectedVerifications);
                    expect(importAccounting.mock.calls[0][1]).toEqual({
                        mode: 'replace_period',
                        startDate: parsedDocs[0].startDate,
                        endDate: parsedDocs[parsedDocs.length - 1].endDate,
                    });
                });
            });
        });
