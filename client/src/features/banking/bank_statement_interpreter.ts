import { banking } from "../../proto/compiled_proto.js";
import { I18n } from "../../core/i18n.js";
import type { BankingManager } from "./banking_manager.js";

export interface ParsedBankStatement {
    formatName?: string;
    accountNumber?: string;
    iban?: string;
    transactions: banking.IBankTransactionProto[];
}

export interface StatementFileContext {
    fileName: string;
    text: string;
    rawBytes: Uint8Array;
}

export type StatementFormatParser = (ctx: StatementFileContext) => ParsedBankStatement | null | Promise<ParsedBankStatement | null>;

/**
 * Decodes raw bytes to string, trying UTF-8 first and falling back to Windows-1252 / ISO-8859-1
 * which is commonly used in Swedish bank exports. Also strips UTF-8 BOM if present.
 */
export function decodeStatementText(rawBytes: Uint8Array): string {
    let decoded = '';
    try {
        const utf8Decoder = new TextDecoder('utf-8', { fatal: true });
        decoded = utf8Decoder.decode(rawBytes);
    } catch {
        const latin1Decoder = new TextDecoder('windows-1252');
        decoded = latin1Decoder.decode(rawBytes);
    }

    if (decoded.charCodeAt(0) === 0xFEFF) {
        decoded = decoded.slice(1);
    }
    return decoded;
}

/**
 * Parses Swedish formatted decimal amounts (e.g. "-1 533,75", "-28 765", "55216.19", or "189000,00") into integer cents/ören.
 */
export function parseSwedishAmountToCents(amountStr?: string | null): number {
    if (!amountStr) return 0;
    const clean = amountStr.replace(/[\s\u00A0]/g, '').replace(',', '.');
    const parsed = parseFloat(clean);
    return isNaN(parsed) ? 0 : Math.round(parsed * 100);
}

/**
 * Parses ISO date string "YYYY-MM-DD" or "YYYYMMDD" into integer YYYYMMDD (e.g. 20260825).
 */
export function parseDateToDateId(dateStr?: string | null): number | null {
    if (!dateStr) return null;
    const clean = dateStr.trim().replace(/-/g, '');
    const num = parseInt(clean, 10);
    return isNaN(num) || clean.length !== 8 ? null : num;
}

/**
 * Helper to split a CSV line by delimiter and strip surrounding quotes from cells.
 */
export function parseCsvLine(line: string, delimiter: string = ';'): string[] {
    return line.split(delimiter).map(c => {
        let trimmed = c.trim();
        if (trimmed.startsWith('"') && trimmed.endsWith('"') && trimmed.length >= 2) {
            trimmed = trimmed.substring(1, trimmed.length - 1).trim();
        }
        return trimmed;
    });
}

/**
 * Unzips entries from a ZIP / XLSX binary ArrayBuffer using standard DecompressionStream.
 * Zero external npm dependencies.
 */
export async function unzipEntries(rawBytes: Uint8Array): Promise<Map<string, Uint8Array>> {
    const entries = new Map<string, Uint8Array>();
    if (rawBytes.length < 30) return entries;

    const view = new DataView(rawBytes.buffer, rawBytes.byteOffset, rawBytes.byteLength);
    let offset = 0;

    while (offset + 30 <= rawBytes.length) {
        const signature = view.getUint32(offset, true);
        if (signature !== 0x04034b50) {
            break; // Stop when no more local file headers
        }

        const compressionMethod = view.getUint16(offset + 8, true);
        const compressedSize = view.getUint32(offset + 18, true);
        const fileNameLength = view.getUint16(offset + 26, true);
        const extraFieldLength = view.getUint16(offset + 28, true);

        const fileNameBytes = rawBytes.subarray(offset + 30, offset + 30 + fileNameLength);
        const fileName = new TextDecoder().decode(fileNameBytes);

        const dataOffset = offset + 30 + fileNameLength + extraFieldLength;
        const dataEnd = dataOffset + compressedSize;

        if (dataEnd > rawBytes.length) {
            break;
        }

        const compressedData = rawBytes.subarray(dataOffset, dataEnd);

        if (compressionMethod === 0) {
            // Uncompressed
            entries.set(fileName, compressedData);
        } else if (compressionMethod === 8) {
            // Deflate
            try {
                const stream = new ReadableStream({
                    start(controller) {
                        controller.enqueue(compressedData);
                        controller.close();
                    }
                }).pipeThrough(new DecompressionStream('deflate-raw'));
                const uncompressedBuffer = await new Response(stream).arrayBuffer();
                entries.set(fileName, new Uint8Array(uncompressedBuffer));
            } catch (e) {
                console.warn(`Failed to decompress ZIP entry "${fileName}":`, e);
            }
        }

        offset = dataEnd;
    }

    return entries;
}

/**
 * Parses XML sheet rows from an XLSX worksheet into a 2D string array.
 */
export function parseSheetRows(sheetXml: string, sharedStrings: string[] = []): string[][] {
    const parser = new DOMParser();
    const doc = parser.parseFromString(sheetXml, 'text/xml');
    const rows: string[][] = [];

    const rowElements = doc.querySelectorAll('row');
    rowElements.forEach(rowEl => {
        const rowCells: string[] = [];
        const cellElements = rowEl.querySelectorAll('c');
        cellElements.forEach(cellEl => {
            const cellRef = cellEl.getAttribute('r') || '';
            const cellType = cellEl.getAttribute('t');
            const valEl = cellEl.querySelector('v');
            const inlineTextEl = cellEl.querySelector('t');

            let val = '';
            if (valEl) {
                val = valEl.textContent || '';
                if (cellType === 's') {
                    const idx = parseInt(val, 10);
                    val = sharedStrings[idx] || val;
                }
            } else if (inlineTextEl) {
                val = inlineTextEl.textContent || '';
            }

            // Extract column index from cellRef (e.g. "C5" -> col "C" -> index 2)
            const colLetters = cellRef.replace(/[0-9]/g, '').toUpperCase();
            let colIdx = 0;
            for (let i = 0; i < colLetters.length; i++) {
                colIdx = colIdx * 26 + (colLetters.charCodeAt(i) - 64);
            }
            const zeroColIdx = colIdx > 0 ? colIdx - 1 : rowCells.length;
            rowCells[zeroColIdx] = val.trim();
        });
        rows.push(rowCells);
    });

    return rows;
}

/**
 * Automatic bank account matching algorithm.
 * Matches statement account number, IBAN, or type against registered company bank accounts.
 */
export function matchBankAccount(
    statement: ParsedBankStatement,
    accounts: banking.IBankAccountProto[]
): banking.IBankAccountProto | null {
    if (!accounts || accounts.length === 0) return null;
    if (accounts.length === 1) return accounts[0];

    const rawStmtAccount = statement.accountNumber || '';
    const cleanStmtAccount = rawStmtAccount.replace(/[^0-9a-zA-Z]/g, '').toLowerCase();

    // 1. Check account number / IBAN matching
    if (cleanStmtAccount.length > 0) {
        const matches = accounts.filter(acc => {
            const cleanAccNum = (acc.accountNumber || '').replace(/[^0-9a-zA-Z]/g, '').toLowerCase();
            const cleanClearing = (acc.clearingNumber || '').replace(/[^0-9a-zA-Z]/g, '').toLowerCase();
            const cleanCombined = cleanClearing + cleanAccNum;
            const cleanIban = (acc.iban || '').replace(/[^0-9a-zA-Z]/g, '').toLowerCase();

            if (cleanAccNum && cleanStmtAccount === cleanAccNum) return true;
            if (cleanCombined && cleanStmtAccount === cleanCombined) return true;
            if (cleanIban && cleanStmtAccount === cleanIban) return true;
            if (cleanAccNum && cleanAccNum.length >= 4 && cleanStmtAccount.endsWith(cleanAccNum)) return true;
            return false;
        });

        if (matches.length === 1) {
            return matches[0];
        }
    }

    // 2. Special matching for Skattekonto
    if (statement.formatName === 'Skattekonto CSV') {
        const skattMatches = accounts.filter(acc => {
            const accName = (acc.accountName || '').toLowerCase();
            const bankName = (acc.bankName || '').toLowerCase();
            return acc.accountingAccountNumber === 1630 ||
                   accName.includes('skatt') ||
                   bankName.includes('skatteverket') ||
                   bankName.includes('skatt');
        });
        if (skattMatches.length === 1) {
            return skattMatches[0];
        }
    }

    // 3. Special matching for Svea CSV
    if (statement.formatName === 'Svea CSV') {
        const sveaMatches = accounts.filter(acc => {
            const accName = (acc.accountName || '').toLowerCase();
            const bankName = (acc.bankName || '').toLowerCase();
            return bankName.includes('svea') ||
                   accName.includes('svea') ||
                   (acc.accountingAccountNumber === 1930 && accounts.filter(a => a.accountingAccountNumber === 1930).length === 1);
        });
        if (sveaMatches.length === 1) {
            return sveaMatches[0];
        }
    }

    return null;
}

/**
 * Sequential bank statement interpreter.
 * Loads a file into memory and iteratively runs through dedicated parser functions.
 * The first parser that successfully recognizes and parses the format stops the iteration.
 */
export class BankStatementInterpreter {
    /**
     * Dedicated parser functions called in order.
     */
    private parsers: StatementFormatParser[] = [
        (ctx) => this.parseHandelsbanken(ctx),
        (ctx) => this.parseSkattekonto(ctx),
        (ctx) => this.parseSkandiabanken(ctx),
        (ctx) => this.parseSvea(ctx),
    ];

    /**
     * Interprets a raw bank statement file by reading it into memory and testing
     * each dedicated parsing function iteratively until one succeeds.
     */
    async parse(file: File): Promise<ParsedBankStatement> {
        const arrayBuffer = await file.arrayBuffer();
        const rawBytes = new Uint8Array(arrayBuffer);
        const text = decodeStatementText(rawBytes);

        const ctx: StatementFileContext = {
            fileName: file.name,
            text,
            rawBytes,
        };

        for (const parseFn of this.parsers) {
            try {
                const result = await parseFn(ctx);
                if (result != null) {
                    console.log(`[BankStatementInterpreter] Successfully parsed "${file.name}" using parser "${result.formatName || 'unnamed'}" (${result.transactions.length} transactions)`);
                    return result;
                }
            } catch (err) {
                // If a parser throws, continue to try subsequent parsers
                console.debug(`[BankStatementInterpreter] Parser failed for "${file.name}":`, err);
            }
        }

        throw new Error(I18n.t('ERROR_UNRECOGNIZED_STATEMENT_FORMAT') || "Kunde inte känna igen filformatet för kontoutdraget.");
    }

    /**
     * Parses statement file and uploads transactions to the target bank account.
     */
    async parseAndUpload(
        file: File,
        accountId: number,
        bankingManager: BankingManager
    ): Promise<banking.IBankTransactionProto[]> {
        const parsed = await this.parse(file);
        if (parsed.transactions && parsed.transactions.length > 0) {
            return await bankingManager.addTransactions(accountId, parsed.transactions);
        }
        return [];
    }

    // =========================================================================
    // Dedicated Format Parsers
    // =========================================================================

    /**
     * Handelsbanken CSV / TXT statement parser
     */
    protected parseHandelsbanken(ctx: StatementFileContext): ParsedBankStatement | null {
        const text = ctx.text;
        if (!text) return null;

        const lines = text.split(/\r?\n/).map(l => l.trim()).filter(l => l.length > 0);
        if (lines.length < 2) return null;

        let delimiter = ';';
        let headerIndex = -1;

        for (let i = 0; i < Math.min(lines.length, 5); i++) {
            const line = lines[i];
            if (line.startsWith('sep=')) {
                delimiter = line.substring(4).trim() || ';';
                continue;
            }
            const normalized = line.toLowerCase();
            if (normalized.includes('kontonr') && (normalized.includes('bokf') || normalized.includes('ins') || normalized.includes('referens'))) {
                headerIndex = i;
                break;
            }
        }

        if (headerIndex === -1) {
            return null;
        }

        const headerLine = lines[headerIndex];
        const headers = parseCsvLine(headerLine, delimiter).map(h => h.toLowerCase());

        const idxAccountNr = headers.findIndex(h => h === 'kontonr' || h === 'kontonummer' || h === 'konto nr' || h.startsWith('kontonr'));
        const idxBookingDate = headers.findIndex(h => h.includes('bokf'));
        const idxValueDate = headers.findIndex(h => h.includes('valutadag') && !h.includes('saldo'));
        const idxReference = headers.findIndex(h => h === 'referens' || h.startsWith('referens'));
        const idxAmount = headers.findIndex(h => h.includes('ins') && h.includes('uttag'));
        const idxBalance = headers.findIndex(h => h.includes('bokf') && h.includes('saldo'));
        const idxSwishRef = headers.findIndex(h => h.includes('referens swish') || h.includes('swish referens'));
        const idxSwishSender = headers.findIndex(h => h.includes('avs') && h.includes('swish'));

        if (idxBookingDate === -1 || idxAmount === -1) {
            return null;
        }

        let detectedAccountNumber: string | undefined;
        const transactions: banking.IBankTransactionProto[] = [];

        for (let i = headerIndex + 1; i < lines.length; i++) {
            const line = lines[i];
            const cols = parseCsvLine(line, delimiter);
            if (cols.length <= Math.max(idxBookingDate, idxAmount)) continue;

            const dateStr = cols[idxBookingDate];
            const amountStr = cols[idxAmount];

            // Skip summary / balance header rows where date or amount is blank
            if (!dateStr || !amountStr) continue;

            const dateId = parseDateToDateId(dateStr);
            if (!dateId) continue;

            if (!detectedAccountNumber && idxAccountNr !== -1 && cols[idxAccountNr]) {
                detectedAccountNumber = cols[idxAccountNr];
            }

            const valueDateStr = idxValueDate !== -1 ? cols[idxValueDate] : undefined;
            const valueDateId = parseDateToDateId(valueDateStr) || dateId;
            const amount = parseSwedishAmountToCents(amountStr);
            const balanceStr = idxBalance !== -1 ? cols[idxBalance] : undefined;
            const balanceAfter = balanceStr ? parseSwedishAmountToCents(balanceStr) : undefined;
            const text = idxReference !== -1 ? cols[idxReference] : '';
            const swishRef = idxSwishRef !== -1 ? cols[idxSwishRef] : undefined;
            const swishSender = idxSwishSender !== -1 ? cols[idxSwishSender] : undefined;

            const tx = banking.BankTransactionProto.create({
                dateId,
                valueDateId,
                amount,
                balanceAfter: balanceAfter !== undefined ? balanceAfter : undefined,
                text: text || undefined,
                swishReference: swishRef || undefined,
                swishSender: swishSender || undefined,
            });

            transactions.push(tx);
        }

        if (transactions.length === 0) {
            return null;
        }

        return {
            formatName: "Handelsbanken CSV",
            accountNumber: detectedAccountNumber,
            transactions,
        };
    }

    /**
     * Skatteverket Skattekonto CSV statement parser
     */
    protected parseSkattekonto(ctx: StatementFileContext): ParsedBankStatement | null {
        const text = ctx.text;
        if (!text) return null;

        const lines = text.split(/\r?\n/).map(l => l.trim()).filter(l => l.length > 0);
        if (lines.length < 2) return null;

        // Check if file contains Skattekonto markers
        const hasSaldoMarker = lines.some(l => l.includes('Ingående saldo') || l.includes('Utgående saldo') || l.includes('preliminärskatt') || l.includes('Arbetsgivaravgift') || l.includes('Intäktsränta') || l.includes('Kostnadsränta'));
        if (!hasSaldoMarker && !ctx.fileName.toLowerCase().includes('skatt')) {
            return null;
        }

        let detectedOrgNumber: string | undefined;
        const transactions: banking.IBankTransactionProto[] = [];

        // Check first line for organization number (e.g. "559436-0876")
        if (lines.length > 0) {
            const firstCols = parseCsvLine(lines[0], ';');
            for (const col of firstCols) {
                if (/^\d{6}-?\d{4}$/.test(col)) {
                    detectedOrgNumber = col;
                    break;
                }
            }
        }

        for (const line of lines) {
            const cols = parseCsvLine(line, ';');
            if (cols.length < 3) continue;

            const dateStr = cols[0];
            const textDesc = cols[1];
            const amountStr = cols[2];

            // Only rows with a valid date in column 0 are transactions
            const dateId = parseDateToDateId(dateStr);
            if (!dateId || !amountStr) continue;

            const amount = parseSwedishAmountToCents(amountStr);

            const tx = banking.BankTransactionProto.create({
                dateId,
                valueDateId: dateId,
                amount,
                text: textDesc || undefined,
            });

            transactions.push(tx);
        }

        if (transactions.length === 0) {
            return null;
        }

        return {
            formatName: "Skattekonto CSV",
            accountNumber: detectedOrgNumber,
            transactions,
        };
    }

    /**
     * Skandiabanken XLSX statement parser
     * 
     * Structure:
     * Row 1: ["Kontonummer", "9159-965.652-5"]
     * Row 2: ["Period", "2026-01-01 - 2026-08-27"]
     * Row 4: ["Bokf. datum", "Beskrivning", "Belopp", "Saldo"]
     * Rows 5+: ["2026-07-07", "hönsnät avbitare fönsterskydd", "-577", "55216.19"]
     */
    protected async parseSkandiabanken(ctx: StatementFileContext): Promise<ParsedBankStatement | null> {
        // Must be a ZIP / XLSX archive (PK\x03\x04 signature)
        if (ctx.rawBytes.length < 4 || ctx.rawBytes[0] !== 0x50 || ctx.rawBytes[1] !== 0x4B) {
            return null;
        }

        const entries = await unzipEntries(ctx.rawBytes);
        const sheetEntry = entries.get('xl/worksheets/sheet1.xml');
        if (!sheetEntry) {
            return null;
        }

        const sheetXml = new TextDecoder().decode(sheetEntry);

        // Parse shared strings if present
        const sharedStrings: string[] = [];
        const sharedEntry = entries.get('xl/sharedStrings.xml');
        if (sharedEntry) {
            const sharedXml = new TextDecoder().decode(sharedEntry);
            const parser = new DOMParser();
            const doc = parser.parseFromString(sharedXml, 'text/xml');
            const strElements = doc.querySelectorAll('si');
            strElements.forEach(si => {
                const tEl = si.querySelector('t');
                sharedStrings.push(tEl?.textContent || '');
            });
        }

        const rows = parseSheetRows(sheetXml, sharedStrings);
        if (rows.length < 4) {
            return null;
        }

        let detectedAccountNumber: string | undefined;
        let headerIndex = -1;

        // Search for account number and table header
        for (let i = 0; i < Math.min(rows.length, 10); i++) {
            const row = rows[i];
            if (!detectedAccountNumber && row[0]?.toLowerCase().includes('kontonummer') && row[1]) {
                detectedAccountNumber = row[1];
            }
            if (row.some(c => c.toLowerCase().includes('bokf') || c.toLowerCase().includes('datum')) &&
                row.some(c => c.toLowerCase().includes('belopp'))) {
                headerIndex = i;
            }
        }

        if (headerIndex === -1) {
            return null;
        }

        const headerRow = rows[headerIndex].map(c => c.toLowerCase());
        const idxDate = headerRow.findIndex(c => c.includes('bokf') || c.includes('datum'));
        const idxText = headerRow.findIndex(c => c.includes('beskrivning') || c.includes('text') || c.includes('referens'));
        const idxAmount = headerRow.findIndex(c => c.includes('belopp'));
        const idxBalance = headerRow.findIndex(c => c.includes('saldo'));

        if (idxDate === -1 || idxAmount === -1) {
            return null;
        }

        const transactions: banking.IBankTransactionProto[] = [];

        for (let i = headerIndex + 1; i < rows.length; i++) {
            const row = rows[i];
            const dateStr = row[idxDate];
            const amountStr = row[idxAmount];

            if (!dateStr || !amountStr) continue;

            const dateId = parseDateToDateId(dateStr);
            if (!dateId) continue;

            const text = idxText !== -1 ? row[idxText] : '';
            const amount = parseSwedishAmountToCents(amountStr);
            const balanceStr = idxBalance !== -1 ? row[idxBalance] : undefined;
            const balanceAfter = balanceStr ? parseSwedishAmountToCents(balanceStr) : undefined;

            const tx = banking.BankTransactionProto.create({
                dateId,
                valueDateId: dateId,
                amount,
                balanceAfter: balanceAfter !== undefined ? balanceAfter : undefined,
                text: text || undefined,
            });

            transactions.push(tx);
        }

        if (transactions.length === 0) {
            return null;
        }

        return {
            formatName: "Skandiabanken XLSX",
            accountNumber: detectedAccountNumber,
            transactions,
        };
    }

    /**
     * Svea Bank CSV statement parser
     * 
     * Structure:
     * Date,Description,Amount,Balance
     * 2026-07-15,Utlägg Kristofer,-150.0000,446.8200
     */
    protected parseSvea(ctx: StatementFileContext): ParsedBankStatement | null {
        const text = ctx.text;
        if (!text) return null;

        const lines = text.split(/\r?\n/).map(l => l.trim()).filter(l => l.length > 0);
        if (lines.length < 2) return null;

        let delimiter = ',';
        let headerIndex = -1;

        for (let i = 0; i < Math.min(lines.length, 5); i++) {
            const line = lines[i];
            const lower = line.toLowerCase();
            if ((lower.includes('date') || lower.includes('datum')) &&
                (lower.includes('description') || lower.includes('beskrivning')) &&
                (lower.includes('amount') || lower.includes('belopp'))) {
                delimiter = line.includes(';') ? ';' : ',';
                headerIndex = i;
                break;
            }
        }

        if (headerIndex === -1) {
            return null;
        }

        const headerLine = lines[headerIndex];
        const headers = parseCsvLine(headerLine, delimiter).map(h => h.toLowerCase());

        const idxDate = headers.findIndex(h => h === 'date' || h === 'datum' || h.startsWith('date') || h.startsWith('datum'));
        const idxDesc = headers.findIndex(h => h === 'description' || h === 'beskrivning' || h.startsWith('desc') || h.startsWith('beskr'));
        const idxAmount = headers.findIndex(h => h === 'amount' || h === 'belopp' || h.startsWith('amount') || h.startsWith('belopp'));
        const idxBalance = headers.findIndex(h => h === 'balance' || h === 'saldo' || h.startsWith('balance') || h.startsWith('saldo'));

        if (idxDate === -1 || idxAmount === -1) {
            return null;
        }

        const transactions: banking.IBankTransactionProto[] = [];

        for (let i = headerIndex + 1; i < lines.length; i++) {
            const line = lines[i];
            const cols = parseCsvLine(line, delimiter);
            if (cols.length <= Math.max(idxDate, idxAmount)) continue;

            const dateStr = cols[idxDate];
            const amountStr = cols[idxAmount];
            if (!dateStr || !amountStr) continue;

            const dateId = parseDateToDateId(dateStr);
            if (!dateId) continue;

            const textDesc = idxDesc !== -1 ? cols[idxDesc] : '';
            const amount = parseSwedishAmountToCents(amountStr);
            const balanceStr = idxBalance !== -1 ? cols[idxBalance] : undefined;
            const balanceAfter = balanceStr ? parseSwedishAmountToCents(balanceStr) : undefined;

            const tx = banking.BankTransactionProto.create({
                dateId,
                valueDateId: dateId,
                amount,
                balanceAfter: balanceAfter !== undefined ? balanceAfter : undefined,
                text: textDesc || undefined,
            });

            transactions.push(tx);
        }

        if (transactions.length === 0) {
            return null;
        }

        return {
            formatName: "Svea CSV",
            transactions,
        };
    }
}

