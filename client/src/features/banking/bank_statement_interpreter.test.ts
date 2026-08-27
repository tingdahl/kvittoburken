import { describe, it, expect, vi } from "vitest";
import { BankStatementInterpreter } from "./bank_statement_interpreter.js";
import { banking } from "../../proto/compiled_proto.js";

describe("BankStatementInterpreter", () => {
    it("throws error when no parser recognizes the statement format", async () => {
        const interpreter = new BankStatementInterpreter();
        const dummyFile = new File(["unknown,raw,data"], "unknown.xyz", { type: "text/plain" });

        await expect(interpreter.parse(dummyFile)).rejects.toThrow(/ERROR_UNRECOGNIZED_STATEMENT_FORMAT|Kunde inte känna igen/);
    });

    it("stops iteration at the first successful parser", async () => {
        class TestInterpreter extends BankStatementInterpreter {
            public callCount1 = 0;
            public callCount2 = 0;

            constructor() {
                super();
                (this as any).parsers = [
                    (ctx: any) => {
                        this.callCount1++;
                        if (ctx.fileName.endsWith(".first")) {
                            return {
                                formatName: "FirstFormat",
                                transactions: [
                                    banking.BankTransactionProto.create({
                                        transactionId: 1,
                                        dateId: 20260827,
                                        amount: 10000,
                                        text: "Test 1",
                                    }),
                                ],
                            };
                        }
                        return null;
                    },
                    (ctx: any) => {
                        this.callCount2++;
                        return {
                            formatName: "SecondFormat",
                            transactions: [],
                        };
                    },
                ];
            }
        }

        const interpreter = new TestInterpreter();
        const file1 = new File(["test data"], "statement.first", { type: "text/plain" });
        const result = await interpreter.parse(file1);

        expect(result.formatName).toBe("FirstFormat");
        expect(result.transactions).toHaveLength(1);
        expect(interpreter.callCount1).toBe(1);
        expect(interpreter.callCount2).toBe(0); // Did not call second parser
    });

    it("continues to subsequent parsers if an earlier parser throws", async () => {
        class TestInterpreter extends BankStatementInterpreter {
            constructor() {
                super();
                (this as any).parsers = [
                    () => {
                        throw new Error("Parser crash");
                    },
                    (ctx: any) => {
                        return {
                            formatName: "FallbackFormat",
                            transactions: [
                                banking.BankTransactionProto.create({
                                    transactionId: 2,
                                    dateId: 20260827,
                                    amount: -5000,
                                    text: "Fallback test",
                                }),
                            ],
                        };
                    },
                ];
            }
        }

        const interpreter = new TestInterpreter();
        const file = new File(["test"], "statement.csv", { type: "text/csv" });
        const result = await interpreter.parse(file);

        expect(result.formatName).toBe("FallbackFormat");
        expect(result.transactions[0].text).toBe("Fallback test");
    });

    it("parses and uploads transactions via BankingManager", async () => {
        class TestInterpreter extends BankStatementInterpreter {
            constructor() {
                super();
                (this as any).parsers = [
                    () => ({
                        formatName: "MockFormat",
                        transactions: [
                            banking.BankTransactionProto.create({
                                transactionId: 1,
                                dateId: 20260801,
                                amount: 25000,
                                text: "Deposit",
                            }),
                        ],
                    }),
                ];
            }
        }

        const interpreter = new TestInterpreter();
        const dummyFile = new File(["sample"], "statement.csv", { type: "text/csv" });
        const mockBankingManager: any = {
            addTransactions: vi.fn().mockResolvedValue([
                banking.BankTransactionProto.create({
                    transactionId: 1,
                    text: "Deposit",
                }),
            ]),
        };

        const added = await interpreter.parseAndUpload(dummyFile, 42, mockBankingManager);
        expect(mockBankingManager.addTransactions).toHaveBeenCalledWith(42, expect.any(Array));
        expect(added).toHaveLength(1);
    });

    it("successfully parses Handelsbanken CSV format (including Windows-1252 Swedish characters)", async () => {
        const interpreter = new BankStatementInterpreter();
        // Sample Handelsbanken CSV format with sep=; and ISO-8859-1 chars
        const csvContent = [
            "sep=;",
            "Kontohavare;Kontonr;IBAN;BIC;Kontoform;Valuta;Kontoförande kontor;Datum intervall;Kontor;Bokföringsdag;Reskontradag;Valutadag;Referens;Insättning/Uttag;Bokfört saldo;Aktuellt saldo;Valutadagssaldo;Referens Swish;Avsändar-id Swish;",
            "Nordiska Handelsbolaget AB;123456789;SE0060000000000123456789;HANDSESS;Affärskonto;SEK;1234 Staden;2026-07-01 - 2026-08-25;;;;;;;;201946,29;201946,29;;;",
            "Nordiska Handelsbolaget AB;123456789;SE0060000000000123456789;HANDSESS;Affärskonto;SEK;1234 Staden;2026-07-01 - 2026-08-25;6450;2026-08-25;2026-08-25;2026-08-25;982341512401;118600,00;201946,29;;;;;",
            "Nordiska Handelsbolaget AB;123456789;SE0060000000000123456789;HANDSESS;Affärskonto;SEK;1234 Staden;2026-07-01 - 2026-08-25;6846;2026-08-24;2026-08-24;2026-08-24;Kontorsmaterial City;-2471,00;83346,29;;;;;",
            "Nordiska Handelsbolaget AB;123456789;SE0060000000000123456789;HANDSESS;Affärskonto;SEK;1234 Staden;2026-07-01 - 2026-08-25;6846;2026-07-27;2026-07-27;2026-07-27;Lön Personal Juli;-37250,00;141702,24;;;;;",
            "Nordiska Handelsbolaget AB;123456789;SE0060000000000123456789;HANDSESS;Affärskonto;SEK;1234 Staden;2026-07-01 - 2026-08-25;6886;2026-08-04;2026-08-04;2026-08-04;Molntjänster Nord;-0,45;140005,29;;;;;",
        ].join("\r\n");

        const dummyFile = new File([csvContent], "Transaktioner_123456789_2026-08-25_1351.csv", { type: "text/csv" });
        const result = await interpreter.parse(dummyFile);

        expect(result.formatName).toBe("Handelsbanken CSV");
        expect(result.accountNumber).toBe("123456789");
        expect(result.transactions).toHaveLength(4);

        // Transaction 1: 118 600 kr deposit
        expect(result.transactions[0].dateId).toBe(20260825);
        expect(result.transactions[0].text).toBe("982341512401");
        expect(result.transactions[0].amount).toBe(11860000);
        expect(result.transactions[0].balanceAfter).toBe(20194629);

        // Transaction 2: 2 471 kr withdrawal
        expect(result.transactions[1].dateId).toBe(20260824);
        expect(result.transactions[1].text).toBe("Kontorsmaterial City");
        expect(result.transactions[1].amount).toBe(-247100);
        expect(result.transactions[1].balanceAfter).toBe(8334629);

        // Transaction 3: Swedish character in text
        expect(result.transactions[2].dateId).toBe(20260727);
        expect(result.transactions[2].text).toBe("Lön Personal Juli");
        expect(result.transactions[2].amount).toBe(-3725000);

        // Transaction 4: -0,45 kr withdrawal (45 cents)
        expect(result.transactions[3].dateId).toBe(20260804);
        expect(result.transactions[3].text).toBe("Molntjänster Nord");
        expect(result.transactions[3].amount).toBe(-45);
    });

    it("successfully parses Skattekonto CSV format (including UTF-8 BOM and space-separated amounts)", async () => {
        const interpreter = new BankStatementInterpreter();
        const csvContent = [
            '"Nordiska Handelsbolaget AB";"556000-0000";""',
            '"" ; "" ; ""',
            '"";"Ingående saldo 2026-07-05";"32 793"',
            '"2026-07-09";"Inbetalning bokförd 260708";"260 000"',
            '"2026-07-13";"Debiterad preliminärskatt";"-28 765"',
            '"2026-07-13";"Arbetsgivaravgift juni 2026";"-17 291"',
            '"2026-07-13";"Avdragen skatt juni 2026";"-13 854"',
            '"2026-08-01";"Intäktsränta";"185"',
            '"";"Utgående saldo 2026-08-01";"233 068"',
        ].join("\r\n");

        const dummyFile = new File([csvContent], "Kontoutdrag 556000-0000 2026-07-05--2026-08-01.csv", { type: "text/csv" });
        const result = await interpreter.parse(dummyFile);

        expect(result.formatName).toBe("Skattekonto CSV");
        expect(result.accountNumber).toBe("556000-0000");
        expect(result.transactions).toHaveLength(5);

        // Transaction 1: Inbetalning 260 000 kr
        expect(result.transactions[0].dateId).toBe(20260709);
        expect(result.transactions[0].text).toBe("Inbetalning bokförd 260708");
        expect(result.transactions[0].amount).toBe(26000000);

        // Transaction 2: Debiterad preliminärskatt -28 765 kr
        expect(result.transactions[1].dateId).toBe(20260713);
        expect(result.transactions[1].text).toBe("Debiterad preliminärskatt");
        expect(result.transactions[1].amount).toBe(-2876500);

        // Transaction 3: Arbetsgivaravgift -17 291 kr
        expect(result.transactions[2].dateId).toBe(20260713);
        expect(result.transactions[2].text).toBe("Arbetsgivaravgift juni 2026");
        expect(result.transactions[2].amount).toBe(-1729100);

        // Transaction 4: Avdragen skatt -13 854 kr
        expect(result.transactions[3].dateId).toBe(20260713);
        expect(result.transactions[3].text).toBe("Avdragen skatt juni 2026");
        expect(result.transactions[3].amount).toBe(-1385400);

        // Transaction 5: Intäktsränta 185 kr
        expect(result.transactions[4].dateId).toBe(20260801);
        expect(result.transactions[4].text).toBe("Intäktsränta");
        expect(result.transactions[4].amount).toBe(18500);
    });

    it("successfully parses Skandiabanken XLSX file and matches account", async () => {
        const interpreter = new BankStatementInterpreter();
        // Load the anonymized Skandiabanken fixture
        const fs = await import("node:fs/promises");
        const path = await import("node:path");
        const filePath = path.resolve(process.cwd(), "test_data/bank_statements/skandiabanken_kontoutdrag.xlsx");
        const buffer = await fs.readFile(filePath);

        const file = new File([buffer], "skandiabanken_kontoutdrag.xlsx", {
            type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
        });

        const result = await interpreter.parse(file);
        expect(result.formatName).toBe("Skandiabanken XLSX");
        expect(result.accountNumber).toBe("9150-123.456-7");
        expect(result.transactions).toHaveLength(5);

        // Transaction 1: 2026-07-07, -577 kr, Saldo: 55216.19
        expect(result.transactions[0].dateId).toBe(20260707);
        expect(result.transactions[0].text).toBe("Trädgårdsverktyg & Bygg");
        expect(result.transactions[0].amount).toBe(-57700);
        expect(result.transactions[0].balanceAfter).toBe(5521619);

        // Transaction 2: 2026-07-02, -349 kr, Saldo: 55793.19
        expect(result.transactions[1].dateId).toBe(20260702);
        expect(result.transactions[1].amount).toBe(-34900);

        // Test matching
        const { matchBankAccount } = await import("./bank_statement_interpreter.js");
        const accounts: banking.IBankAccountProto[] = [
            banking.BankAccountProto.create({
                accountId: 1,
                bankName: "Skandiabanken",
                accountName: "Företagskonto",
                clearingNumber: "9150",
                accountNumber: "1234567",
            }),
            banking.BankAccountProto.create({
                accountId: 2,
                bankName: "Handelsbanken",
                accountName: "Huvudkonto",
                clearingNumber: "1234",
                accountNumber: "123456789",
            }),
        ];

        const matched = matchBankAccount(result, accounts);
        expect(matched).toBeDefined();
        expect(matched?.accountId).toBe(1);
    });

    it("successfully parses Svea CSV format and matches account", async () => {
        const interpreter = new BankStatementInterpreter();
        const csvContent = [
            "Date,Description,Amount,Balance",
            "2026-07-15,Kaffe och fika kontor,-150.0000,446.8200",
            "2026-05-28,Serverhosting Europa,-99.9700,596.8200",
            "2026-01-26,Tågbiljett tjänsteresa,-434.1600,696.7900",
        ].join("\r\n");

        const dummyFile = new File([csvContent], "1930-Företagskonto _ affärskonto 2026-01-01 - 2026-08-27.csv", { type: "text/csv" });
        const result = await interpreter.parse(dummyFile);

        expect(result.formatName).toBe("Svea CSV");
        expect(result.transactions).toHaveLength(3);

        // Transaction 1: 2026-07-15, Kaffe och fika kontor, -150.00 kr, Saldo: 446.82 kr
        expect(result.transactions[0].dateId).toBe(20260715);
        expect(result.transactions[0].text).toBe("Kaffe och fika kontor");
        expect(result.transactions[0].amount).toBe(-15000);
        expect(result.transactions[0].balanceAfter).toBe(44682);

        // Transaction 2: 2026-05-28, Serverhosting Europa, -99.97 kr, Saldo: 596.82 kr
        expect(result.transactions[1].dateId).toBe(20260528);
        expect(result.transactions[1].text).toBe("Serverhosting Europa");
        expect(result.transactions[1].amount).toBe(-9997);
        expect(result.transactions[1].balanceAfter).toBe(59682);

        // Transaction 3: 2026-01-26, -434.16 kr
        expect(result.transactions[2].dateId).toBe(20260126);
        expect(result.transactions[2].amount).toBe(-43416);

        // Test matching
        const { matchBankAccount } = await import("./bank_statement_interpreter.js");
        const accounts: banking.IBankAccountProto[] = [
            banking.BankAccountProto.create({
                accountId: 10,
                bankName: "Svea Bank",
                accountName: "Företagskonto / affärskonto",
                accountingAccountNumber: 1930,
            }),
            banking.BankAccountProto.create({
                accountId: 20,
                bankName: "Handelsbanken",
                accountName: "Huvudkonto",
                accountingAccountNumber: 1931,
            }),
        ];

        const matched = matchBankAccount(result, accounts);
        expect(matched).toBeDefined();
        expect(matched?.accountId).toBe(10);
    });
});




