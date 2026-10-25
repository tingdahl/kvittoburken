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
