import { describe, it, expect } from "vitest";
import fs from "node:fs/promises";
import path from "node:path";
import { BankStatementInterpreter } from "./bank_statement_interpreter.js";

describe("BankStatementInterpreter - Fixtures Directory Testing", () => {
    const fixturesDir = path.resolve(process.cwd(), "test_data/bank_statements");

    it("parses all statement files in the test_data/bank_statements directory", async () => {
        const fileNames = await fs.readdir(fixturesDir);
        expect(fileNames.length).toBeGreaterThan(0);

        const interpreter = new BankStatementInterpreter();

        for (const fileName of fileNames) {
            // Ignore hidden files or temp files
            if (fileName.startsWith(".") || fileName.startsWith("_")) continue;

            const filePath = path.join(fixturesDir, fileName);
            const stats = await fs.stat(filePath);
            if (!stats.isFile()) continue;

            const buffer = await fs.readFile(filePath);
            const dummyFile = new File([buffer], fileName);

            const result = await interpreter.parse(dummyFile);

            expect(result).toBeDefined();
            expect(result.formatName).toBeTruthy();
            expect(result.transactions.length).toBeGreaterThan(0);

            for (const tx of result.transactions) {
                // dateId must be valid 8-digit integer YYYYMMDD
                expect(tx.dateId).toBeDefined();
                expect(typeof tx.dateId).toBe("number");
                expect(String(tx.dateId)).toMatch(/^\d{8}$/);

                // amount must be a valid number / Long
                expect(tx.amount).toBeDefined();
                expect(isNaN(Number(tx.amount))).toBe(false);

                // balanceAfter if present must be a valid number / Long
                if (tx.balanceAfter !== undefined && tx.balanceAfter !== null) {
                    expect(isNaN(Number(tx.balanceAfter))).toBe(false);
                }
            }

            console.log(`[Fixture Test] Successfully parsed "${fileName}" (${result.formatName}): ${result.transactions.length} transactions`);
        }
    });
});
