export {
    escapeHtml,
} from "@tingdahl/tsutils/html";

export {
    uploadToSignedUrl,
    fetchSignedUrlData,
} from "@tingdahl/tsutils/net";

export {
    dateStringFromDateNumber,
    getMonthNumberFromDateNumber,
    getYearFromDateNumber,
    getDayOfMonthFromDateNumber,
    getDateNumber,
} from "@tingdahl/tsutils/date";

export {
    showConfirmationDialog,
    runWithBusy,
    type ConfirmationOptions,
    type BusyOptions,
} from "@tingdahl/tsutils/ui";

export function getCurrencyString(amount: number): string {
    const amountInCurrency = amount / 100;
    return new Intl.NumberFormat('sv-SE', { style: 'currency', currency: 'SEK' }).format(amountInCurrency);
}

/**
 * Extracts the fiscal year from an integer transaction ID (e.g. 20260001 -> 2026).
 */
export function getTransactionYear(transactionId: number): number {
    let year = transactionId;
    while (year > 9999) {
        year = Math.floor(year / 10);
    }
    return year;
}

/**
 * Extracts the per-year sequence number from an integer transaction ID (e.g. 20260001 -> 1).
 */
export function getTransactionNumber(transactionId: number): number {
    let multiplier = 1;
    let temp = transactionId;
    while (temp > 9999) {
        temp = Math.floor(temp / 10);
        multiplier *= 10;
    }
    return transactionId % multiplier;
}

/**
 * Formats an integer transaction ID (e.g. 20260001) as "YYYY-<number>" (e.g. "2026-1").
 */
export function formatTransactionId(transactionId?: number | null): string {
    if (!transactionId || transactionId <= 0) return '-';
    if (transactionId <= 9999) return String(transactionId);
    return `${getTransactionYear(transactionId)}-${getTransactionNumber(transactionId)}`;
}
