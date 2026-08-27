import { accounting, companies } from "../../proto/compiled_proto.js";
import { getYearFromDateNumber } from "../../core/utils.js";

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
    amount: number; // in SEK (decimal) or öre (integer)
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

export interface SieDocument {
    flag: number;
    programName: string;
    programVersion: string;
    sieType: number;
    companyName: string;
    organizationNumber?: string;
    currency: string;
    financialYears: { yearIndex: number; startDate: number; endDate: number }[];
    accounts: SieAccount[];
    initialBalances: { accountNumber: number; amount: number }[];
    verifications: SieVerification[];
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

export class SieHandler {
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
