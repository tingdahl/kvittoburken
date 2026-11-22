import { accounting, companies } from "../../proto/compiled_proto.js";
import { getYearFromDateNumber } from "../../core/utils.js";
import type { AccountingManager } from "./accounting_manager.js";

// Standard SIE Tags
export const SIE_TAG_FLAGGA = '#FLAGGA';
export const SIE_TAG_PROGRAM = '#PROGRAM';
export const SIE_TAG_FORMAT = '#FORMAT';
export const SIE_TAG_GEN = '#GEN';
export const SIE_TAG_SIETYP = '#SIETYP';
export const SIE_TAG_FNAMN = '#FNAMN';
export const SIE_TAG_ORGNR = '#ORGNR';
export const SIE_TAG_VALUTA = '#VALUTA';
export const SIE_TAG_RAR = '#RAR';
export const SIE_TAG_KONTO = '#KONTO';
export const SIE_TAG_IB = '#IB';
export const SIE_TAG_UB = '#UB';
export const SIE_TAG_RES = '#RES';
export const SIE_TAG_VER = '#VER';
export const SIE_TAG_TRANS = '#TRANS';
export const SIE_TAG_RTRANS = '#RTRANS';
export const SIE_TAG_BTRANS = '#BTRANS';

export type SieImportMode = 'replace_period' | 'append' | 'replace_all';

export interface SieExportOptions {
    year?: number; // 0 or undefined for all years
    programName?: string;
    programVersion?: string;
    series?: string;
}

export interface SieAccount {
    number: number;
    name: string;
}

export interface SieTransactionRow {
    accountNumber: number;
    amount: number; // in öre (integer)
    dateId?: number;
    text?: string;
}

export interface SieVerification {
    series: string;
    verNumber: number | string;
    dateId: number;
    description: string;
    rows: SieTransactionRow[];
}

export interface SieFinancialYear {
    yearIndex: number;
    startDate: number;
    endDate: number;
}

export interface SieDocument {
    flag: number;
    programName: string;
    programVersion: string;
    format: string;
    sieType: number;
    companyName: string;
    organizationNumber?: string;
    currency: string;
    financialYears: SieFinancialYear[];
    accounts: SieAccount[];
    initialBalances: { accountNumber: number; amount: number }[];
    verifications: SieVerification[];
}

export interface SieBalanceDiff {
    accountNumber: number;
    expectedAmount: number;
    sieAmount: number;
    diffAmount: number;
}

export interface SieImportPlan {
    sieDoc: SieDocument;
    startDate: number;
    endDate: number;
    mode: SieImportMode;
    recommendedMode: SieImportMode;
    hasInitialBalances: boolean;
    activeTransactionsToDelete: accounting.ITransactionRowProto[];
    accountsToCreate: accounting.IAccountProto[];
    accountsToEnable: accounting.IAccountProto[];
    willUpdateInitialBalance: boolean;
    initialBalanceColumns: Record<number, number>;
    lockedConflict: boolean;
    balanceDiffs: SieBalanceDiff[];
    verificationsToCreate: SieVerification[];
}

// IBM Code Page 437 (PC8) mapping for bytes 0x80..0xFF
const CP437_HIGH_TABLE: readonly string[] = [
    '\u00C7', '\u00FC', '\u00E9', '\u00E2', '\u00E4', '\u00E0', '\u00E5', '\u00E7', // 0x80-0x87: Çüéâäàåç
    '\u00EA', '\u00EB', '\u00E8', '\u00EF', '\u00EE', '\u00EC', '\u00C4', '\u00C5', // 0x88-0x8F: êëèïîìÄÅ
    '\u00C9', '\u00E6', '\u00C6', '\u00F4', '\u00F6', '\u00F2', '\u00FB', '\u00F9', // 0x90-0x97: ÉæÆôöòûù
    '\u00FF', '\u00D6', '\u00DC', '\u00A2', '\u00A3', '\u00A5', '\u20A7', '\u0192', // 0x98-0x9F: ÿÖÜ¢£¥₧ƒ
    '\u00E1', '\u00ED', '\u00F3', '\u00FA', '\u00F1', '\u00D1', '\u00AA', '\u00BA', // 0xA0-0xA7
    '\u00BF', '\u2310', '\u00AC', '\u00BD', '\u00BC', '\u00A1', '\u00AB', '\u00BB', // 0xA8-0xAF
    '\u2591', '\u2592', '\u2593', '\u2502', '\u2524', '\u2561', '\u2562', '\u2556', // 0xB0-0xB7
    '\u2555', '\u2563', '\u2551', '\u2557', '\u255D', '\u255C', '\u255B', '\u2510', // 0xB8-0xBF
    '\u2514', '\u2534', '\u252C', '\u251C', '\u2500', '\u253C', '\u255E', '\u255F', // 0xC0-0xC7
    '\u255A', '\u2554', '\u2569', '\u2566', '\u2560', '\u2550', '\u256C', '\u2567', // 0xC8-0xCF
    '\u2568', '\u2564', '\u2565', '\u2559', '\u2558', '\u2552', '\u2553', '\u256B', // 0xD0-0xD7
    '\u256A', '\u2518', '\u250C', '\u2588', '\u2584', '\u258C', '\u2590', '\u2580', // 0xD8-0xDF
    '\u03B1', '\u00DF', '\u0393', '\u03C0', '\u03A3', '\u03C3', '\u00B5', '\u03C4', // 0xE0-0xE7
    '\u03A6', '\u0398', '\u03A9', '\u03B4', '\u221E', '\u03C6', '\u03B5', '\u2229', // 0xE8-0xEF
    '\u2261', '\u00B1', '\u2265', '\u2264', '\u2320', '\u2321', '\u00F7', '\u2248', // 0xF0-0xF7
    '\u00B0', '\u2219', '\u00B7', '\u221A', '\u207F', '\u00B2', '\u25A0', '\u00A0', // 0xF8-0xFF
];

/**
 * Decodes raw SIE4 bytes into a JavaScript UTF-16 string.
 * Supports UTF-8 (with or without BOM) and IBM CP437 / PC8 (standard SIE4 encoding).
 */
export function decodeSieBytes(input: Uint8Array | ArrayBuffer): string {
    const bytes = input instanceof Uint8Array ? input : new Uint8Array(input);
    if (bytes.length >= 3 && bytes[0] === 0xEF && bytes[1] === 0xBB && bytes[2] === 0xBF) {
        return new TextDecoder('utf-8').decode(bytes.subarray(3));
    }

    // Try strict UTF-8 first; CP437 Swedish letters (å=0x86, ä=0x84, ö=0x94, Å=0x8F, Ä=0x8E, Ö=0x99)
    // are invalid UTF-8 sequences and will throw, falling through to CP437 decoding.
    try {
        return new TextDecoder('utf-8', { fatal: true }).decode(bytes);
    } catch {
        let out = '';
        for (let i = 0; i < bytes.length; i++) {
            const b = bytes[i];
            out += b < 0x80 ? String.fromCharCode(b) : CP437_HIGH_TABLE[b - 0x80];
        }
        return out;
    }
}

/**
 * Tokenizes a single SIE4 line, respecting quoted strings ("..." with \" escapes)
 * and braced object dimension lists ({...}).
 */
export function tokenizeSieLine(line: string): string[] {
    const tokens: string[] = [];
    const n = line.length;
    let i = 0;

    while (i < n) {
        while (i < n && (line[i] === ' ' || line[i] === '\t')) {
            i++;
        }
        if (i >= n) break;

        const ch = line[i];
        if (ch === '"') {
            i++;
            let str = '';
            while (i < n) {
                if (line[i] === '\\' && i + 1 < n) {
                    str += line[i + 1];
                    i += 2;
                    continue;
                }
                if (line[i] === '"') {
                    i++;
                    break;
                }
                str += line[i];
                i++;
            }
            tokens.push(str);
        } else if (ch === '{') {
            const start = i;
            let depth = 0;
            while (i < n) {
                if (line[i] === '{') depth++;
                else if (line[i] === '}') {
                    depth--;
                    if (depth === 0) {
                        i++;
                        break;
                    }
                }
                i++;
            }
            tokens.push(line.slice(start, i));
        } else {
            const start = i;
            while (i < n && line[i] !== ' ' && line[i] !== '\t') {
                i++;
            }
            tokens.push(line.slice(start, i));
        }
    }

    return tokens;
}

/**
 * Escapes strings according to SIE format specification.
 * Replaces newlines with space and escapes double quotes.
 */
export function escapeSieString(text?: string | null): string {
    if (!text) return '';
    return text
        .replace(/[\r\n]+/g, ' ')
        .replace(/"/g, '\\"')
        .trim();
}

/**
 * Converts integer öre (cents) to standard decimal SEK string format (e.g. -1500.00).
 */
export function formatSieAmount(amountInCents: number | Long | null | undefined): string {
    if (amountInCents == null) return '0.00';
    const num = typeof amountInCents === 'number' ? amountInCents : Number(amountInCents);
    return (num / 100).toFixed(2);
}

/**
 * Parses a decimal string amount into integer öre (cents).
 */
export function parseSieAmount(amountStr: string): number {
    const parsed = parseFloat(amountStr.replace(',', '.').trim());
    if (isNaN(parsed)) return 0;
    return Math.round(parsed * 100);
}

function parseSieDate(dateStr: string): number | null {
    const trimmed = dateStr.trim();
    if (!/^\d{8}$/.test(trimmed)) return null;
    const year = Number.parseInt(trimmed.slice(0, 4), 10);
    const month = Number.parseInt(trimmed.slice(4, 6), 10);
    const day = Number.parseInt(trimmed.slice(6, 8), 10);
    if (month < 1 || month > 12 || day < 1 || day > 31) return null;
    const dt = new Date(Date.UTC(year, month - 1, day));
    if (dt.getUTCFullYear() !== year || dt.getUTCMonth() !== month - 1 || dt.getUTCDate() !== day) {
        return null;
    }
    return year * 10000 + month * 100 + day;
}

function toNumber(val: number | Long | null | undefined): number {
    if (val == null) return 0;
    return typeof val === 'number' ? val : Number(val);
}

function getCancelledTransactionIds(transactions: accounting.ITransactionRowProto[]): Set<number> {
    const cancelled = new Set<number>();
    for (const tx of transactions) {
        if (tx.cancelsTransactionId && tx.cancelsTransactionId > 0) {
            cancelled.add(tx.cancelsTransactionId);
        }
    }
    return cancelled;
}

function isActiveTransaction(tx: accounting.ITransactionRowProto, cancelledIds: Set<number>): boolean {
    const cancelsId = tx.cancelsTransactionId ?? 0;
    if (cancelsId > 0) return false;
    if (tx.transactionId != null && cancelledIds.has(tx.transactionId)) return false;
    return true;
}

function computeOpeningBalancesBefore(
    accountingData: accounting.IAccountingProto,
    beforeDate: number
): Map<number, number> {
    const balances = new Map<number, number>();

    if (accountingData.initialBalance?.columns) {
        for (const [accStr, rawVal] of Object.entries(accountingData.initialBalance.columns)) {
            const acc = Number.parseInt(accStr, 10);
            const val = toNumber(rawVal);
            if (acc >= 1000 && acc <= 2999 && val !== 0) {
                balances.set(acc, (balances.get(acc) || 0) + val);
            }
        }
    }

    const transactions = accountingData.transactions || [];
    const cancelledIds = getCancelledTransactionIds(transactions);

    for (const tx of transactions) {
        if (!isActiveTransaction(tx, cancelledIds)) continue;
        const dateId = tx.dateId ?? 0;
        if (dateId >= beforeDate) continue;
        if (!tx.columns) continue;
        for (const [accStr, rawVal] of Object.entries(tx.columns)) {
            const acc = Number.parseInt(accStr, 10);
            const val = toNumber(rawVal);
            if (acc >= 1000 && acc <= 2999 && val !== 0) {
                balances.set(acc, (balances.get(acc) || 0) + val);
            }
        }
    }

    for (const [acc, val] of balances.entries()) {
        if (val === 0) balances.delete(acc);
    }

    return balances;
}

export class SieHandler {
    /**
     * Parses a SIE4 file (string, Uint8Array, or ArrayBuffer) into a structured SieDocument.
     */
    static parseSie4(input: string | Uint8Array | ArrayBuffer): SieDocument {
        const text = typeof input === 'string' ? input : decodeSieBytes(input);
        const lines = text.replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n');

        const doc: SieDocument = {
            flag: 0,
            programName: '',
            programVersion: '',
            format: '',
            sieType: 0,
            companyName: '',
            currency: 'SEK',
            financialYears: [],
            accounts: [],
            initialBalances: [],
            verifications: [],
        };

        const accountsMap = new Map<number, string>();
        const ibMap = new Map<number, number>();
        let currentVer: {
            series: string;
            verNumber: string;
            dateId: number;
            description: string;
            columns: Map<number, number>;
        } | null = null;
        let inBlock = false;
        let hasSieHeader = false;

        for (let lineIdx = 0; lineIdx < lines.length; lineIdx++) {
            const line = lines[lineIdx].trim();
            if (!line) continue;

            if (line === '{') {
                if (currentVer) inBlock = true;
                continue;
            }
            if (line === '}') {
                if (currentVer && inBlock) {
                    const rows: SieTransactionRow[] = [];
                    const sortedAccs = Array.from(currentVer.columns.keys()).sort((a, b) => a - b);
                    for (const acc of sortedAccs) {
                        const amt = currentVer.columns.get(acc) || 0;
                        if (amt !== 0) {
                            rows.push({ accountNumber: acc, amount: amt });
                        }
                    }
                    if (rows.length > 0) {
                        doc.verifications.push({
                            series: currentVer.series,
                            verNumber: currentVer.verNumber,
                            dateId: currentVer.dateId,
                            description: currentVer.description,
                            rows,
                        });
                    }
                    currentVer = null;
                    inBlock = false;
                }
                continue;
            }

            if (!line.startsWith('#')) continue;

            const tokens = tokenizeSieLine(line);
            if (tokens.length === 0) continue;
            const tag = tokens[0].toUpperCase();

            switch (tag) {
                case SIE_TAG_FLAGGA:
                    hasSieHeader = true;
                    if (tokens.length >= 2) doc.flag = Number.parseInt(tokens[1], 10) || 0;
                    break;
                case SIE_TAG_PROGRAM:
                    hasSieHeader = true;
                    if (tokens.length >= 2) doc.programName = tokens[1];
                    if (tokens.length >= 3) doc.programVersion = tokens[2];
                    break;
                case SIE_TAG_FORMAT:
                    hasSieHeader = true;
                    if (tokens.length >= 2) doc.format = tokens[1];
                    break;
                case SIE_TAG_SIETYP:
                    hasSieHeader = true;
                    if (tokens.length >= 2) doc.sieType = Number.parseInt(tokens[1], 10) || 0;
                    break;
                case SIE_TAG_FNAMN:
                    hasSieHeader = true;
                    if (tokens.length >= 2) doc.companyName = tokens[1];
                    break;
                case SIE_TAG_ORGNR:
                    if (tokens.length >= 2) doc.organizationNumber = tokens[1];
                    break;
                case SIE_TAG_VALUTA:
                    if (tokens.length >= 2) doc.currency = tokens[1];
                    break;
                case SIE_TAG_RAR:
                    if (tokens.length >= 4) {
                        const yearIndex = Number.parseInt(tokens[1], 10);
                        const startDate = parseSieDate(tokens[2]);
                        const endDate = parseSieDate(tokens[3]);
                        if (!isNaN(yearIndex) && startDate != null && endDate != null) {
                            doc.financialYears.push({ yearIndex, startDate, endDate });
                        }
                    }
                    break;
                case SIE_TAG_KONTO:
                    if (tokens.length >= 3) {
                        const accNum = Number.parseInt(tokens[1], 10);
                        if (!isNaN(accNum) && accNum > 0 && accNum <= 9999) {
                            accountsMap.set(accNum, tokens[2]);
                        }
                    }
                    break;
                case SIE_TAG_IB:
                    if (tokens.length >= 4) {
                        const yearIndex = Number.parseInt(tokens[1], 10);
                        const accNum = Number.parseInt(tokens[2], 10);
                        const amt = parseSieAmount(tokens[3]);
                        if (yearIndex === 0 && !isNaN(accNum) && accNum > 0 && accNum <= 9999 && amt !== 0) {
                            const next = (ibMap.get(accNum) || 0) + amt;
                            if (next === 0) ibMap.delete(accNum);
                            else ibMap.set(accNum, next);
                        }
                    }
                    break;
                case SIE_TAG_VER: {
                    if (tokens.length < 4) {
                        throw new Error(`Invalid #VER on line ${lineIdx + 1}`);
                    }
                    const verDate = parseSieDate(tokens[3]);
                    if (verDate == null) {
                        throw new Error(`Invalid date in #VER on line ${lineIdx + 1}: ${tokens[3]}`);
                    }
                    const rawDesc = tokens.length >= 5 ? tokens[4].trim() : '';
                    const desc = rawDesc || `Verifikation ${tokens[1]}${tokens[2]}`;
                    currentVer = {
                        series: tokens[1],
                        verNumber: tokens[2],
                        dateId: verDate,
                        description: desc,
                        columns: new Map<number, number>(),
                    };
                    inBlock = false;
                    break;
                }
                case SIE_TAG_TRANS:
                case SIE_TAG_RTRANS:
                    if (currentVer && inBlock && tokens.length >= 3) {
                        const accNum = Number.parseInt(tokens[1], 10);
                        const amtIdx = tokens[2].startsWith('{') ? 3 : 2;
                        if (amtIdx < tokens.length && !isNaN(accNum) && accNum > 0 && accNum <= 9999) {
                            const amt = parseSieAmount(tokens[amtIdx]);
                            if (amt !== 0) {
                                currentVer.columns.set(accNum, (currentVer.columns.get(accNum) || 0) + amt);
                            }
                        }
                    }
                    break;
                case SIE_TAG_BTRANS:
                    // Struck-through line in SIE4; intentionally ignored.
                    break;
            }
        }

        if (!hasSieHeader && doc.verifications.length === 0) {
            throw new Error('Invalid or empty SIE4 file');
        }
        if (doc.sieType !== 0 && doc.sieType !== 4) {
            throw new Error(`Unsupported SIE type: ${doc.sieType} (only SIE4 is supported)`);
        }

        // Validate every verification is balanced and has at least 2 non-zero rows
        for (let i = 0; i < doc.verifications.length; i++) {
            const ver = doc.verifications[i];
            const sum = ver.rows.reduce((s, r) => s + r.amount, 0);
            if (sum !== 0) {
                throw new Error(`Verification ${ver.series}${ver.verNumber} is not balanced (diff ${formatSieAmount(sum)})`);
            }
            if (ver.rows.length < 2) {
                throw new Error(`Verification ${ver.series}${ver.verNumber} has fewer than 2 non-zero rows`);
            }
        }

        // Sort accounts, initial balances, and verifications deterministically
        doc.accounts = Array.from(accountsMap.entries())
            .sort((a, b) => a[0] - b[0])
            .map(([number, name]) => ({ number, name }));

        doc.initialBalances = Array.from(ibMap.entries())
            .sort((a, b) => a[0] - b[0])
            .map(([accountNumber, amount]) => ({ accountNumber, amount }));

        doc.verifications.sort((a, b) => a.dateId - b.dateId);

        return doc;
    }

    /**
     * Determines the primary [startDate, endDate] period of a parsed SieDocument.
     */
    static getDocumentPeriod(sieDoc: SieDocument): { startDate: number; endDate: number } {
        const rar0 = sieDoc.financialYears.find(fy => fy.yearIndex === 0);
        if (rar0 && rar0.startDate > 0 && rar0.endDate >= rar0.startDate) {
            return { startDate: rar0.startDate, endDate: rar0.endDate };
        }
        if (sieDoc.verifications.length === 0) {
            return { startDate: 0, endDate: 0 };
        }
        let minD = sieDoc.verifications[0].dateId;
        let maxD = sieDoc.verifications[0].dateId;
        for (const v of sieDoc.verifications) {
            if (v.dateId < minD) minD = v.dateId;
            if (v.dateId > maxD) maxD = v.dateId;
        }
        return { startDate: minD, endDate: maxD };
    }

    /**
     * Computes a dry-run import plan against the current accounting state without modifying anything.
     */
    static planImport(
        sieDoc: SieDocument,
        accountingData: accounting.IAccountingProto,
        allMergedAccounts: accounting.IAccountProto[],
        requestedMode?: SieImportMode
    ): SieImportPlan {
        const { startDate, endDate } = this.getDocumentPeriod(sieDoc);
        const hasIB = sieDoc.initialBalances.length > 0;
        const hasRar0 = sieDoc.financialYears.some(fy => fy.yearIndex === 0);
        const recommendedMode: SieImportMode = (hasIB || hasRar0) ? 'replace_period' : 'append';
        const mode: SieImportMode = requestedMode || recommendedMode;

        const lockedUntil = accountingData.settings?.lockedUntilDateId ?? 0;
        const allTransactions = accountingData.transactions || [];
        const cancelledIds = getCancelledTransactionIds(allTransactions);

        const activeTransactionsToDelete: accounting.ITransactionRowProto[] = [];
        let hasEarlierActiveTx = false;
        let lockedConflict = false;

        for (const tx of allTransactions) {
            if (!isActiveTransaction(tx, cancelledIds)) continue;
            const dateId = tx.dateId ?? 0;

            let willReplace = false;
            if (mode === 'replace_all') {
                willReplace = true;
            } else if (mode === 'replace_period') {
                if (startDate > 0 && dateId >= startDate && dateId <= endDate) {
                    willReplace = true;
                } else if (startDate > 0 && dateId < startDate) {
                    hasEarlierActiveTx = true;
                }
            } else if (mode === 'append') {
                if (startDate > 0 && dateId < startDate) {
                    hasEarlierActiveTx = true;
                }
            }

            if (willReplace) {
                activeTransactionsToDelete.push(tx);
                if (lockedUntil > 0 && dateId <= lockedUntil) {
                    lockedConflict = true;
                }
            }
        }

        if (lockedUntil > 0) {
            for (const v of sieDoc.verifications) {
                if (v.dateId <= lockedUntil) {
                    lockedConflict = true;
                    break;
                }
            }
            if (mode === 'replace_period' && startDate > 0 && startDate <= lockedUntil) {
                lockedConflict = true;
            }
            if (mode === 'replace_all') {
                lockedConflict = true;
            }
        }

        // Initial balance handling:
        // - replace_all or (replace_period with no earlier transactions): update initial_balance if #IB 0 is present
        // - replace_period with earlier transactions: keep initial_balance and cross-check #IB 0 against cumulative balances
        let willUpdateInitialBalance = false;
        const initialBalanceColumns: Record<number, number> = {};
        const balanceDiffs: SieBalanceDiff[] = [];

        if (hasIB) {
            for (const ib of sieDoc.initialBalances) {
                if (ib.amount !== 0) {
                    initialBalanceColumns[ib.accountNumber] = ib.amount;
                }
            }
        }

        if (mode === 'replace_all') {
            willUpdateInitialBalance = hasIB;
        } else if (mode === 'replace_period') {
            if (!hasEarlierActiveTx) {
                willUpdateInitialBalance = hasIB;
            } else if (hasIB && startDate > 0) {
                const expected = computeOpeningBalancesBefore(accountingData, startDate);
                const sieIbMap = new Map<number, number>();
                for (const ib of sieDoc.initialBalances) {
                    if (ib.accountNumber >= 1000 && ib.accountNumber <= 2999 && ib.amount !== 0) {
                        sieIbMap.set(ib.accountNumber, ib.amount);
                    }
                }
                const allAccs = new Set<number>([...expected.keys(), ...sieIbMap.keys()]);
                const sortedAccs = Array.from(allAccs).sort((a, b) => a - b);
                for (const acc of sortedAccs) {
                    const exp = expected.get(acc) || 0;
                    const got = sieIbMap.get(acc) || 0;
                    if (exp !== got) {
                        balanceDiffs.push({
                            accountNumber: acc,
                            expectedAmount: exp,
                            sieAmount: got,
                            diffAmount: got - exp,
                        });
                    }
                }
            }
        }

        // Collect referenced accounts (only accounts actually used in #IB 0 or #VER)
        const referencedAccounts = new Set<number>();
        for (const ib of sieDoc.initialBalances) {
            if (ib.amount !== 0) referencedAccounts.add(ib.accountNumber);
        }
        for (const ver of sieDoc.verifications) {
            for (const r of ver.rows) {
                if (r.amount !== 0) referencedAccounts.add(r.accountNumber);
            }
        }

        const sieAccountNames = new Map<number, string>();
        for (const acc of sieDoc.accounts) {
            sieAccountNames.set(acc.number, acc.name);
        }

        const existingMergedMap = new Map<number, accounting.IAccountProto>();
        for (const acc of allMergedAccounts) {
            if (acc.number != null) existingMergedMap.set(acc.number, acc);
        }

        const accountsToCreate: accounting.IAccountProto[] = [];
        const accountsToEnable: accounting.IAccountProto[] = [];

        for (const accNum of Array.from(referencedAccounts).sort((a, b) => a - b)) {
            const existing = existingMergedMap.get(accNum);
            if (!existing) {
                accountsToCreate.push({
                    number: accNum,
                    name: sieAccountNames.get(accNum) || `Konto ${accNum}`,
                    disabled: false,
                    standardAccount: false,
                });
            } else if (existing.disabled) {
                accountsToEnable.push({
                    ...existing,
                    disabled: false,
                });
            }
        }

        return {
            sieDoc,
            startDate,
            endDate,
            mode,
            recommendedMode,
            hasInitialBalances: hasIB,
            activeTransactionsToDelete,
            accountsToCreate,
            accountsToEnable,
            willUpdateInitialBalance,
            initialBalanceColumns,
            lockedConflict,
            balanceDiffs,
            verificationsToCreate: sieDoc.verifications,
        };
    }

    /**
     * Simulates applying a plan to an in-memory AccountingProto copy.
     * Useful for previewing a multi-file import sequentially before sending any API requests.
     */
    static simulatePlan(
        accountingData: accounting.IAccountingProto,
        plan: SieImportPlan
    ): accounting.IAccountingProto {
        const deleteIds = new Set<number>(
            plan.activeTransactionsToDelete
                .map(tx => tx.transactionId)
                .filter((id): id is number => id != null)
        );

        const keptTransactions: accounting.ITransactionRowProto[] = (accountingData.transactions || [])
            .filter(tx => tx.transactionId == null || !deleteIds.has(tx.transactionId));

        let nextSyntheticId = 1;
        const newTransactions: accounting.ITransactionRowProto[] = plan.verificationsToCreate.map(ver => {
            const cols: Record<number, number> = {};
            for (const r of ver.rows) {
                cols[r.accountNumber] = r.amount;
            }
            return {
                transactionId: ver.dateId * 100 + (nextSyntheticId++),
                dateId: ver.dateId,
                description: ver.description,
                columns: cols,
            };
        });

        let initialBalance = accountingData.initialBalance || null;
        if (plan.willUpdateInitialBalance && Object.keys(plan.initialBalanceColumns).length > 0) {
            initialBalance = {
                transactionId: 0,
                dateId: 0,
                description: 'Ingående balans',
                columns: { ...plan.initialBalanceColumns },
            };
        }

        return {
            ...accountingData,
            initialBalance,
            transactions: [...keptTransactions, ...newTransactions],
        };
    }

    /**
     * Executes one or more validated SieImportPlans in a single atomic backend request
     * via AccountingManager.importAccounting.
     */
    static async executeImport(
        planOrPlans: SieImportPlan | SieImportPlan[],
        accountingManager: AccountingManager,
        onProgress?: (current: number, total: number) => void
    ): Promise<void> {
            const plans = Array.isArray(planOrPlans) ? planOrPlans : [planOrPlans];
            if (plans.length === 0) return;

            for (const p of plans) {
                if (p.lockedConflict) {
                    throw new Error('Cannot import into a locked accounting period');
                }
            }

                // Deduplicate accounts to create / enable across all plans
                const accountsByNum = new Map<number, accounting.IAccountProto>();
                for (const p of plans) {
                    for (const acc of p.accountsToCreate) {
                        if (acc.number != null) accountsByNum.set(acc.number, acc);
                    }
                    for (const acc of p.accountsToEnable) {
                        if (acc.number != null) accountsByNum.set(acc.number, acc);
                    }
                }

                        // Initial balance comes from the earliest plan that updates it
                        let initialBalance: accounting.ITransactionRowProto | null = null;
                        for (const p of plans) {
                            if (p.willUpdateInitialBalance && Object.keys(p.initialBalanceColumns).length > 0) {
                                initialBalance = {
                                    transactionId: 0,
                                    dateId: 0,
                                    description: 'Ingående balans',
                                    columns: { ...p.initialBalanceColumns },
                                };
                                break;
                            }
                        }

                            // Combine all verifications into TransactionRowProto entries
                            const transactions: accounting.ITransactionRowProto[] = [];
                            for (const p of plans) {
                                for (const ver of p.verificationsToCreate) {
                                    const columns: Record<number, number> = {};
                                    for (const r of ver.rows) {
                                        if (r.amount !== 0) {
                                            columns[r.accountNumber] = r.amount;
                                        }
                                    }
                                    transactions.push({
                                        dateId: ver.dateId,
                                        description: ver.description,
                                        columns,
                                    });
                                }
                            }

                            const primaryMode = plans[0].mode;
                            const startDates = plans.map(p => p.startDate).filter(d => d > 0);
                            const endDates = plans.map(p => p.endDate).filter(d => d > 0);
                            const startDate = startDates.length > 0 ? Math.min(...startDates) : 0;
                            const endDate = endDates.length > 0 ? Math.max(...endDates) : 0;

                            onProgress?.(0, 1);
                            await accountingManager.importAccounting(
                                {
                                    accounts: Array.from(accountsByNum.values()),
                                    initialBalance,
                                    transactions,
                                },
                                {
                                    mode: primaryMode,
                                    startDate,
                                    endDate,
                                }
                            );
                            onProgress?.(1, 1);
                        }

    /**
     * Generates a SIE Type 4 compliant file content string from accounting and company records.
     */
    static generateSie4(
                            accountingData: accounting.IAccountingProto,
                            companyDetails?: companies.ICompanyProtoRow | null,
                            options: SieExportOptions = {}
                        ): string {
        const selectedYear = options.year ?? 0;
        const programName = options.programName || 'Kvittoburken';
        const programVersion = options.programVersion || '1.0';
        const defaultSeries = options.series || 'A';

        const now = new Date();
        const pad = (n: number) => String(n).padStart(2, '0');
        const genDate = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}`;

        const companyName = companyDetails?.name || 'Företag';
        const orgNr = companyDetails?.legalId ? escapeSieString(companyDetails.legalId) : '';
        const currency = companyDetails?.currency || 'SEK';

        const lines: string[] = [];

        // 1. Header Records
        lines.push(`${SIE_TAG_FLAGGA} 0`);
        lines.push(`${SIE_TAG_PROGRAM} "${escapeSieString(programName)}" ${programVersion}`);
        lines.push(`${SIE_TAG_FORMAT} PC8`);
        lines.push(`${SIE_TAG_GEN} ${genDate}`);
        lines.push(`${SIE_TAG_SIETYP} 4`);
        lines.push(`${SIE_TAG_FNAMN} "${escapeSieString(companyName)}"`);
        if (orgNr) {
            lines.push(`${SIE_TAG_ORGNR} "${orgNr}"`);
        }
        lines.push(`${SIE_TAG_VALUTA} ${currency}`);

        // 2. Financial Year Period (#RAR)
        if (selectedYear > 0) {
            lines.push(`${SIE_TAG_RAR} 0 ${selectedYear}0101 ${selectedYear}1231`);
        } else {
            // Determine actual year bounds from transactions
            const txYears = (accountingData.transactions || [])
                .map(tx => getYearFromDateNumber(tx.dateId ?? 0))
                .filter(y => y > 1900 && y < 2100);

            const minYear = txYears.length > 0 ? Math.min(...txYears) : now.getFullYear();
            const maxYear = txYears.length > 0 ? Math.max(...txYears) : now.getFullYear();
            lines.push(`${SIE_TAG_RAR} 0 ${minYear}0101 ${maxYear}1231`);
        }

        // 3. Chart of Accounts (#KONTO)
        // Collect all accounts from chart of accounts and any extra columns used in transactions
        const accountsMap = new Map<number, string>();
        for (const acc of accountingData.accounts || []) {
            if (acc.number != null) {
                accountsMap.set(acc.number, acc.name || `Konto ${acc.number}`);
            }
        }

        // Check if initial balance uses any accounts
        if (accountingData.initialBalance?.columns) {
            for (const key of Object.keys(accountingData.initialBalance.columns)) {
                const accNum = Number(key);
                if (!accountsMap.has(accNum)) {
                    accountsMap.set(accNum, `Konto ${accNum}`);
                }
            }
        }

        // Filter transactions for export
        const allTransactions = accountingData.transactions || [];
        const filteredTransactions = allTransactions.filter(tx => {
            if (tx.dateId == null) return false;
            const txYear = getYearFromDateNumber(tx.dateId);
            if (selectedYear > 0 && txYear !== selectedYear) {
                return false;
            }
            return true;
        });

        // Ensure all transaction accounts are declared
        for (const tx of filteredTransactions) {
            if (tx.columns) {
                for (const key of Object.keys(tx.columns)) {
                    const accNum = Number(key);
                    if (!accountsMap.has(accNum)) {
                        accountsMap.set(accNum, `Konto ${accNum}`);
                    }
                }
            }
        }

        // Sort accounts by number ascending
        const sortedAccountNumbers = Array.from(accountsMap.keys()).sort((a, b) => a - b);
        for (const accNum of sortedAccountNumbers) {
            const accName = accountsMap.get(accNum) || `Konto ${accNum}`;
            lines.push(`${SIE_TAG_KONTO} ${accNum} "${escapeSieString(accName)}"`);
        }

        // 4. Initial Balances (#IB)
        if (accountingData.initialBalance?.columns) {
            const ibCols = accountingData.initialBalance.columns;
            const sortedIbKeys = Object.keys(ibCols).map(Number).sort((a, b) => a - b);
            for (const accNum of sortedIbKeys) {
                const val = ibCols[accNum];
                if (val !== 0) {
                    lines.push(`${SIE_TAG_IB} 0 ${accNum} ${formatSieAmount(val)}`);
                }
            }
        }

        // 5. Verifications and Transactions (#VER & #TRANS)
        // Sort transactions chronologically, then by transaction ID
        const sortedTransactions = [...filteredTransactions].sort((a, b) => {
            const dateA = a.dateId ?? 0;
            const dateB = b.dateId ?? 0;
            if (dateA !== dateB) return dateA - dateB;
            return (a.transactionId ?? 0) - (b.transactionId ?? 0);
        });

        for (const tx of sortedTransactions) {
            const verNum = tx.transactionId ?? 0;
            const verDate = tx.dateId ?? 0;
            const verDesc = tx.title || tx.description || '';

            lines.push(`${SIE_TAG_VER} "${defaultSeries}" ${verNum} ${verDate} "${escapeSieString(verDesc)}"`);
            lines.push('{');

            if (tx.columns) {
                const colKeys = Object.keys(tx.columns).map(Number).sort((a, b) => a - b);
                for (const accNum of colKeys) {
                    const amount = tx.columns[accNum];
                    if (amount !== 0) {
                        lines.push(`    ${SIE_TAG_TRANS} ${accNum} {} ${formatSieAmount(amount)}`);
                    }
                }
            }

            lines.push('}');
        }

        return lines.join('\r\n') + '\r\n';
    }

    /**
     * Triggers browser download for a generated SIE4 text payload.
     */
    static downloadSie4(content: string, companyId: string, year: number): void {
        const yearStr = year > 0 ? String(year) : 'all';
        const now = new Date();
        const pad = (n: number) => String(n).padStart(2, '0');
        const ts = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}_${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
        const filename = `sie4_${companyId}_${yearStr}_${ts}.se`;

        const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = filename;
        document.body.appendChild(a);
        a.click();
        a.remove();
        URL.revokeObjectURL(url);
    }

    /**
     * Helper to export and trigger download in a single step.
     */
    static exportAndDownload(
        accountingData: accounting.IAccountingProto,
        companyDetails?: companies.ICompanyProtoRow | null,
        year: number = 0
    ): void {
        const content = this.generateSie4(accountingData, companyDetails, { year });
        const compId = companyDetails?.id ? String(companyDetails.id) : 'company';
        this.downloadSie4(content, compId, year);
    }
}
