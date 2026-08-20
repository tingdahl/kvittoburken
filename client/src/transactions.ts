import { transactions } from "./compiled_proto.js";
import { PanelHandler } from "./pagemanager.js";
import { dateStringFromDateNumber, fetchSignedUrlData, getYearFromDateNumber, getCurrencyString } from "./utils.js";
import type { CompanyManager } from "./company.js";

export class TransactionManager {
    private cache: transactions.ITransactionRowProto[] | null = null;
    public companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.cache = [];
        this.companyManager = companyManager;
    }

    async getTransactions(forceRefresh: boolean = false): Promise<transactions.ITransactionRowProto[]> {
        if (this.cache && !forceRefresh) {
            return this.cache;
        }

        await this.fetchTransactions();
        return this.cache || [];
    }

    removeLastTransation() {
        //TODO
    }

    async fetchTransactions() {
        this.cache = [];
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) return;

        try {
            const headers = await this.companyManager.setAuthorizationHeaders({});
            const buffer = await fetchSignedUrlData(`/api/v1/companies/${companyId}/transactions`, { headers });
            const payload = new Uint8Array(buffer);

            const decoded = transactions.TransactionTableProto.decode(payload);
            this.cache = decoded.rows || [];
        } catch (error) {
            console.error("Failed to fetch transactions:", error);
            this.cache = [];
        }
    }

}

export class TransactionPage extends PanelHandler {
    private transactionManager: TransactionManager;
    private yearSelect: HTMLSelectElement;
    private filterTextInput: HTMLInputElement;
    private transactionsTableBody: HTMLTableElement;

    constructor(transactionManager: TransactionManager) {
        super('transactions-panel');
        this.transactionManager = transactionManager;
        this.yearSelect = document.getElementById('transactions-year-select-dropdown') as HTMLSelectElement;
        this.filterTextInput = document.getElementById('transaction-filter-text-input') as HTMLInputElement;
        this.transactionsTableBody = document.getElementById('transactions-table') as HTMLTableElement;
    }

    async init(): Promise<void> {
        await super.init();

        this.yearSelect.addEventListener('change', () => this.updateTransactionsTable());
        this.filterTextInput.addEventListener('input', () => this.updateTransactionsTable());
    }

    async updateTransactionsTable() {
        const year = Number.parseInt(this.yearSelect.value);
        const transactions = await this.transactionManager.getTransactions(false);

        const textFilter = this.filterTextInput.value.toLowerCase();

        //Clear table
        this.transactionsTableBody.innerHTML = '';

        //Add transactions
        for (const transaction of transactions) {
            const transactionYear = getYearFromDateNumber(transaction.dateId ?? 0);
            if (year > 0 && transactionYear !== year) {
                continue;
            }

            if (textFilter && !(transaction.description ?? '').toLowerCase().includes(textFilter)) {
                continue;
            }

            const row = this.transactionsTableBody.insertRow();
            row.classList.add('transaction-row');

            const dateCell = row.insertCell();
            dateCell.textContent = dateStringFromDateNumber(transaction.dateId ?? 0);
            const descriptionCell = row.insertCell();
            descriptionCell.textContent = transaction.description ?? '';

            let amount: number = 0;
            const columns = transaction.columns || {};

            for (const value of Object.values(columns)) {
                const valNum = typeof value === 'number' ? value : (value as any).toNumber();
                if (valNum > 0) {
                    amount += valNum;
                }
            }

            const amountCell = row.insertCell();
            amountCell.textContent = getCurrencyString(amount);

            // Add empty cell for Account column or let it display the main account if any
            const accountCell = row.insertCell();
            accountCell.textContent = ''; // Filled in detail foldout, or left blank in table summary

            // Add click listener to toggle detail foldout
            row.addEventListener('click', () => this.toggleDetailRow(row, transaction));
        }
    }

    private async toggleDetailRow(row: HTMLTableRowElement, transaction: transactions.ITransactionRowProto) {
        const nextRow = row.nextElementSibling as HTMLTableRowElement | null;
        if (nextRow && nextRow.classList.contains('transaction-detail-row')) {
            // Already expanded, collapse it
            nextRow.remove();
            row.classList.remove('expanded');
            return;
        }

        // Collapse any other expanded rows to keep it clean
        const expandedRows = this.transactionsTableBody.querySelectorAll('.transaction-detail-row');
        expandedRows.forEach(r => r.remove());
        const mainRows = this.transactionsTableBody.querySelectorAll('.transaction-row');
        mainRows.forEach(r => r.classList.remove('expanded'));

        // Insert new detail row directly below the clicked row
        row.classList.add('expanded');
        const detailRow = this.transactionsTableBody.insertRow(row.sectionRowIndex + 1);
        detailRow.classList.add('transaction-detail-row');

        const detailCell = detailRow.insertCell();
        detailCell.colSpan = 4; // date, description, amount, account columns
        detailCell.innerHTML = `<div class="transaction-detail-container loading"><p>Laddar detaljer...</p></div>`;

        try {
            const chartOfAccounts = this.transactionManager.companyManager.getChartOfAccounts();
            const accountsData = await chartOfAccounts.getAccounts();
            const accountsList = accountsData.accounts || [];
            const accountsMap = new Map<number, string>();
            for (const acc of accountsList) {
                if (acc.number !== null && acc.number !== undefined) {
                    accountsMap.set(acc.number, acc.name || '');
                }
            }

            const createdAtStr = transaction.createdAtUnixMs
                ? new Date(Number(transaction.createdAtUnixMs)).toLocaleString('sv-SE')
                : 'Okänt';
            const updatedAtStr = transaction.updatedAtUnixMs
                ? new Date(Number(transaction.updatedAtUnixMs)).toLocaleString('sv-SE')
                : 'Okänt';

            let splitRowsHtml = '';
            const columns = transaction.columns || {};
            for (const [accountNumStr, value] of Object.entries(columns)) {
                const valNum = typeof value === 'number' ? value : (value as any).toNumber();
                if (valNum === 0) continue;

                const accountNum = Number.parseInt(accountNumStr);
                const accountName = accountsMap.get(accountNum) || `Konto ${accountNum}`;

                let debitText = '';
                let creditText = '';
                if (valNum > 0) {
                    debitText = getCurrencyString(valNum);
                } else {
                    creditText = getCurrencyString(-valNum);
                }

                splitRowsHtml += `
                    <tr>
                        <td><strong>${accountNum}</strong> - ${accountName}</td>
                        <td>${debitText}</td>
                        <td>${creditText}</td>
                    </tr>
                `;
            }

            detailCell.innerHTML = `
                <div class="transaction-detail-container">
                    <div class="transaction-detail-meta">
                        <div><strong>ID:</strong> ${transaction.transactionId ?? 'Okänt'}</div>
                        <div><strong>Skapad:</strong> ${createdAtStr}</div>
                        <div><strong>Senast uppdaterad:</strong> ${updatedAtStr}</div>
                    </div>
                    <table class="transaction-detail-split-table">
                        <thead>
                            <tr>
                                <th>Konto</th>
                                <th style="text-align: right; width: 150px;">Debet</th>
                                <th style="text-align: right; width: 150px;">Kredit</th>
                            </tr>
                        </thead>
                        <tbody>
                            ${splitRowsHtml || '<tr><td colspan="3">Inga transaktionsrader hittades.</td></tr>'}
                        </tbody>
                    </table>
                </div>
            `;
        } catch (error) {
            console.error("Failed to load transaction details:", error);
            detailCell.innerHTML = `<div class="transaction-detail-container error"><p>Kunde inte ladda detaljer.</p></div>`;
        }
    }

    async refresh(): Promise<void> {
        await this.transactionManager.getTransactions(true);
        await this.updateTransactionsTable();
    }
}