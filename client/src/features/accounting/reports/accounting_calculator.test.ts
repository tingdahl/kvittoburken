import { describe, it, expect } from "vitest";
import { AccountingCalculator } from "./accounting_calculator.js";
import { accounting } from "../../../proto/compiled_proto.js";

describe("AccountingCalculator", () => {
    const mockAccounts: accounting.IAccountProto[] = [
        { number: 1930, name: "Företagskonto" },
        { number: 1510, name: "Kundfordringar" },
        { number: 2081, name: "Aktiekapital" },
        { number: 2440, name: "Leverantörsskulder" },
        { number: 2611, name: "Utgående moms 25%" },
        { number: 2641, name: "Ingående moms 25%" },
        { number: 3001, name: "Försäljning 25%" },
        { number: 4000, name: "Varuinköp" },
        { number: 5010, name: "Lokalhyra" },
        { number: 6570, name: "Bankkostnader" },
        { number: 7010, name: "Löner" },
        { number: 8310, name: "Ränteintäkter" },
        { number: 8410, name: "Räntekostnader" }
    ];

    it("calculates balance sheet with initial balance and transactions", () => {
        const initialBalance: accounting.ITransactionRowProto = {
            columns: {
                1930: 5000000,  // 50 000 kr in bank (Debit)
                2081: -5000000  // 50 000 kr in equity (Credit)
            }
        };

        const transactions: accounting.ITransactionRowProto[] = [
            {
                transactionId: 1,
                dateId: 20260115,
                // Sale: 10 000 kr + 2 500 kr VAT = 12 500 kr to bank
                columns: {
                    1930: 1250000,   // +12 500 kr Debit
                    3001: -1000000,  // -10 000 kr Credit
                    2611: -250000    // -2 500 kr Credit
                }
            },
            {
                transactionId: 2,
                dateId: 20260210,
                // Expense: 4 000 kr purchase + 1 000 kr VAT = 5 000 kr from bank
                columns: {
                    4000: 400000,    // +4 000 kr Debit
                    2641: 100000,    // +1 000 kr Debit (Asset/contra-liability)
                    1930: -500000    // -5 000 kr Credit
                }
            }
        ];

        const calc = new AccountingCalculator(mockAccounts, transactions, initialBalance);
        const bs = calc.calculateBalanceSheet(20260301);

        // Assets: 1930: 50 000 + 12 500 - 5 000 = 57 500 kr (5 750 000 öre)
        expect(calc.getAccountBalance(1930, 20260301)).toBe(5750000);
        expect(bs.totalAssets).toBe(5750000);

        // Period PnL result: Revenues (10 000 kr) - Costs (4 000 kr) = 6 000 kr (600 000 öre)
        expect(bs.calculatedPeriodResult).toBe(600000);

        // Total Assets must equal Total Equity & Liabilities
        // Equity (50 000 + 6 000 profit) + VAT liabilities (2 500 - 1 000 = 1 500) = 57 500 kr
        expect(bs.totalEquityAndLiabilities).toBe(5750000);
        expect(bs.totalAssets).toBe(bs.totalEquityAndLiabilities);
    });

    it("calculates PnL for custom periods accurately", () => {
        const transactions: accounting.ITransactionRowProto[] = [
            {
                transactionId: 1,
                dateId: 20260115,
                columns: {
                    1930: 1000000,
                    3001: -1000000 // 10 000 kr revenue
                }
            },
            {
                transactionId: 2,
                dateId: 20260215,
                columns: {
                    5010: 300000,  // 3 000 kr rent
                    1930: -300000
                }
            },
            {
                transactionId: 3,
                dateId: 20260315,
                columns: {
                    8310: -50000,  // 500 kr financial income
                    8410: 20000,   // 200 kr financial cost
                    1930: 30000
                }
            }
        ];

        const calc = new AccountingCalculator(mockAccounts, transactions, null);
        const pnl = calc.calculatePnL(20260101, 20260331);

        expect(pnl.totalRevenues).toBe(1000000);
        expect(pnl.totalOperatingCosts).toBe(300000);
        expect(pnl.operatingResult).toBe(700000); // 10 000 - 3 000 = 7 000 kr
        expect(pnl.totalFinancialItems).toBe(30000); // 500 - 200 = 300 kr
        expect(pnl.netResult).toBe(730000); // 7 300 kr
    });

    it("properly excludes cancelled and cancelling transactions", () => {
        const transactions: accounting.ITransactionRowProto[] = [
            {
                transactionId: 1,
                dateId: 20260115,
                columns: {
                    1930: 500000,
                    3001: -500000
                }
            },
            {
                transactionId: 2,
                dateId: 20260120,
                cancelsTransactionId: 1, // Cancels tx #1
                columns: {
                    1930: -500000,
                    3001: 500000
                }
            },
            {
                transactionId: 3,
                dateId: 20260201,
                columns: {
                    1930: 200000,
                    3001: -200000
                }
            }
        ];

        const calc = new AccountingCalculator(mockAccounts, transactions, null);
        const pnl = calc.calculatePnL(20260101, 20261231);

        // Only tx #3 should be active
        expect(pnl.totalRevenues).toBe(200000);
        expect(pnl.netResult).toBe(200000);
    });

    it("filters out classes and accounts with zero balance", () => {
        const transactions: accounting.ITransactionRowProto[] = [
            {
                transactionId: 1,
                dateId: 20260115,
                columns: {
                    1930: 100000,
                    3001: -100000
                }
            }
        ];

        const calc = new AccountingCalculator(mockAccounts, transactions, null);
        const bs = calc.calculateBalanceSheet(20261231);

        // Assets should only have group 19 (and account 1930)
        expect(bs.assets.length).toBe(1);
        expect(bs.assets[0].groups.length).toBe(1);
        expect(bs.assets[0].groups[0].accounts[0].accountNumber).toBe(1930);
    });
});
