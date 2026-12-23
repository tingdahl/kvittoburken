import { accounting, files } from "../../proto/compiled_proto.js";
import { PanelHandler, PageManager } from "@tingdahl/tsutils/ui";
import { dateStringFromDateNumber, getYearFromDateNumber, getCurrencyString, formatTransactionId, showConfirmationDialog, escapeHtml } from "../../core/utils.js";
import { AccountingManager } from "./accounting_manager.js";
import { I18n } from "../../core/i18n.js";
import { TransactionDraft } from "./add_transaction/transaction_draft.js";
import { TransactionEditor } from "./transaction_editor/transaction_editor.js";
import { thumbnailToDataUrl } from "../files/thumbnail_utils.js";
import { showUnassignedFilesModal } from "../files/unassigned_files_modal.js";
import { showAttachBankTransactionsModal } from "../banking/attach_bank_transactions_modal.js";
import { HTTP_EVENT_CLICK, CLASS_EXPANDED, CLASS_DRAGOVER } from "../../core/common.js";
import { isReadOnlyMode, applyReadOnlyControlState } from "../../core/read_only.js";
import { ExportDocumentsModal } from "./export_documents_modal.js";

export interface TransactionPageOptions {
    onTransactionSelected?: (transactionId: number | null, replace?: boolean) => void;
    consumePendingTransactionId?: () => number | null;
}

export class TransactionPage extends PanelHandler {
    private accountingManager: AccountingManager;
    private pageManager?: PageManager;
    private onTransactionSelected?: (transactionId: number | null, replace?: boolean) => void;
    private consumePendingTransactionId?: () => number | null;
    private yearSelect: HTMLSelectElement;
    private filterTextInput: HTMLInputElement;
    private showDeletedToggle: HTMLInputElement;
    private transactionsTableBody: HTMLTableElement;
    private activeEditor: TransactionEditor | null = null;
    private renderedTransactions = new Map<number, { transaction: accounting.ITransactionRowProto; isDeleted: boolean }>();
    private pendingTxId: number | null = null;

    constructor(accountingManager: AccountingManager, pageManager?: PageManager, options?: TransactionPageOptions) {
        super('transactions-panel');
        this.accountingManager = accountingManager;
        this.pageManager = pageManager;
        this.onTransactionSelected = options?.onTransactionSelected;
        this.consumePendingTransactionId = options?.consumePendingTransactionId;
        this.yearSelect = document.getElementById('transactions-year-select-dropdown') as HTMLSelectElement;
        this.filterTextInput = document.getElementById('transaction-filter-text-input') as HTMLInputElement;
        this.showDeletedToggle = document.getElementById('show-deleted-transactions-toggle') as HTMLInputElement;
        this.transactionsTableBody = document.getElementById('transactions-table') as HTMLTableElement;
    }

    async init(): Promise<void> {
        await super.init();

        this.yearSelect.addEventListener('change', () => this.updateTransactionsTable());
        this.filterTextInput.addEventListener('input', () => this.updateTransactionsTable());
        if (this.showDeletedToggle) {
            this.showDeletedToggle.checked = false;
            this.showDeletedToggle.addEventListener('change', () => this.updateTransactionsTable());
        }

        const createBtn = document.getElementById('create-transaction-button');
        if (createBtn) {
            createBtn.addEventListener(HTTP_EVENT_CLICK, () => {
                if (this.isReadOnly()) return;
                if (this.pageManager) {
                    this.pageManager.showPanel('add-transaction-panel');
                }
            });
        }

        const exportDocsBtn = document.getElementById('export-documents-button');
        if (exportDocsBtn) {
            exportDocsBtn.addEventListener(HTTP_EVENT_CLICK, () => this.exportDocuments());
        }
    }

    private isReadOnly(): boolean {
        return isReadOnlyMode(this.accountingManager.companyManager?.getCompanyId?.() ?? undefined);
    }

    private applyReadOnlyState(): void {
        const panel = document.getElementById(this.id);
        if (panel) {
            applyReadOnlyControlState(panel, this.isReadOnly());
        }
    }

    async exportDocuments(): Promise<void> {
        const selectedYear = Number.parseInt(this.yearSelect?.value || '0', 10);
        await ExportDocumentsModal.startExport(this.accountingManager, isNaN(selectedYear) ? 0 : selectedYear);
    }


    async updateTransactionsTable() {
        const transactions = await this.accountingManager.getTransactions(false);
        const filesManager = this.accountingManager.companyManager.getFilesManager();
        let allFiles: files.IFileMetadataProto[] = [];
        try {
            allFiles = await filesManager.getFiles(false);
        } catch (e) {
            console.warn("Could not load files for transactions table:", e);
        }

        const filesByTx = new Map<number, files.IFileMetadataProto[]>();
        for (const file of allFiles) {
            if (file.reference?.type === files.ReferenceType.TRANSACTION && file.reference?.id) {
                const txId = typeof file.reference.id === 'number' ? file.reference.id : (file.reference.id as any).toNumber();
                if (!filesByTx.has(txId)) {
                    filesByTx.set(txId, []);
                }
                filesByTx.get(txId)!.push(file);
            }
        }

        const bankingManager = this.accountingManager.companyManager.getBankingManager();
        const bankTxByGlTx = new Map<number, number>();
        try {
            const accounts = await bankingManager.getAccounts(false);
            for (const acc of accounts) {
                for (const tx of acc.transactions || []) {
                    for (const glTxId of tx.transactionIds || []) {
                        bankTxByGlTx.set(glTxId, (bankTxByGlTx.get(glTxId) || 0) + 1);
                    }
                }
            }
        } catch (e) {
            console.warn("Could not load bank transactions for transactions table:", e);
        }

        if (this.yearSelect.options.length === 0) {
            this.updateYearDropdown(transactions);
        }

        // Build set of all cancelled transaction IDs
        const cancelledTransactionIds = new Set<number>();
        for (const tx of transactions) {
            const cancelsId = tx.cancelsTransactionId ?? 0;
            if (cancelsId > 0) {
                cancelledTransactionIds.add(cancelsId);
            }
        }

        if (this.pendingTxId != null) {
            const target = transactions.find(
                t => t.transactionId != null && Number(t.transactionId) === this.pendingTxId
            );
            if (target) {
                const targetIsDeleted =
                    (target.cancelsTransactionId ?? 0) > 0 || cancelledTransactionIds.has(this.pendingTxId);
                if (targetIsDeleted && this.showDeletedToggle && !this.showDeletedToggle.checked) {
                    this.showDeletedToggle.checked = true;
                }
                const targetYear = String(getYearFromDateNumber(target.dateId ?? 0));
                const options = Array.from(this.yearSelect.options);
                if (options.some(o => o.value === targetYear)) {
                    this.yearSelect.value = targetYear;
                } else if (options.some(o => o.value === '0')) {
                    this.yearSelect.value = '0';
                }
                this.filterTextInput.value = '';
            }
        }

        const year = Number.parseInt(this.yearSelect.value);
        const textFilter = this.filterTextInput.value.toLowerCase();
        const showDeleted = this.showDeletedToggle ? this.showDeletedToggle.checked : false;

        const hadExpandedDetail = this.transactionsTableBody.querySelector('.transaction-detail-row') !== null;
        this.collapseAllDetailRows();
        if (hadExpandedDetail && this.pendingTxId == null) {
            this.onTransactionSelected?.(null, true);
        }

        // Clear table
        this.renderedTransactions.clear();
        this.transactionsTableBody.innerHTML = '';

        // Sort transactions by date descending (tie-break by transactionId descending)
        const sortedTransactions = [...transactions].sort((a, b) => {
            const dateDiff = (b.dateId ?? 0) - (a.dateId ?? 0);
            if (dateDiff !== 0) return dateDiff;
            return (b.transactionId ?? 0) - (a.transactionId ?? 0);
        });

        // Add transactions
        for (const transaction of sortedTransactions) {
            const cancelsId = transaction.cancelsTransactionId ?? 0;
            const isCancelling = cancelsId > 0;
            const isCancelled = transaction.transactionId != null && cancelledTransactionIds.has(transaction.transactionId);
            const isDeleted = isCancelling || isCancelled;

            if (!showDeleted && isDeleted) {
                continue;
            }

            const transactionYear = getYearFromDateNumber(transaction.dateId ?? 0);
            if (year > 0 && transactionYear !== year) {
                continue;
            }

            if (textFilter && !(transaction.description ?? '').toLowerCase().includes(textFilter)) {
                continue;
            }

            const row = this.transactionsTableBody.insertRow();
            row.classList.add('transaction-row');
            if (transaction.transactionId != null) {
                const txId = Number(transaction.transactionId);
                row.dataset.txId = String(txId);
                this.renderedTransactions.set(txId, { transaction, isDeleted });
            }
            if (isDeleted) {
                row.classList.add('cancelled');
            }

            const idCell = row.insertCell();
            idCell.classList.add('table-cell-id');
            idCell.textContent = formatTransactionId(transaction.transactionId);

            const dateCell = row.insertCell();
            dateCell.classList.add('table-cell-date');
            dateCell.textContent = dateStringFromDateNumber(transaction.dateId ?? 0);
            const descriptionCell = row.insertCell();
            descriptionCell.classList.add('description-cell');
            descriptionCell.textContent = transaction.description ?? '';
            if (isCancelled) {
                const badge = document.createElement('span');
                badge.className = 'badge-cancelled';
                badge.textContent = I18n.t('DELETED');
                descriptionCell.appendChild(badge);
            }

            const txFiles = transaction.transactionId ? filesByTx.get(transaction.transactionId) : undefined;
            if (txFiles && txFiles.length > 0) {
                const attachBadge = document.createElement('span');
                attachBadge.className = 'attachment-indicator';
                attachBadge.title = `${txFiles.length} ${I18n.t('ATTACHMENTS').toLowerCase()}`;
                attachBadge.textContent = `📎 ${txFiles.length}`;
                descriptionCell.appendChild(attachBadge);
            }

            const bankTxCount = transaction.transactionId ? bankTxByGlTx.get(transaction.transactionId) : undefined;
            if (bankTxCount && bankTxCount > 0) {
                const bankBadge = document.createElement('span');
                bankBadge.className = 'attachment-indicator';
                bankBadge.title = `${bankTxCount} ${I18n.t('COUPLED_BANK_TRANSACTIONS').toLowerCase()}`;
                bankBadge.textContent = `💳 ${bankTxCount}`;
                descriptionCell.appendChild(bankBadge);
            }

            let amount: number = 0;
            const columns = transaction.columns || {};
            const accountEntries: { accountNum: number; absAmount: number }[] = [];

            for (const [accountNumStr, value] of Object.entries(columns)) {
                const valNum = typeof value === 'number' ? value : (value as any).toNumber();
                if (valNum !== 0) {
                    accountEntries.push({
                        accountNum: Number.parseInt(accountNumStr, 10),
                        absAmount: Math.abs(valNum),
                    });
                }
                if (valNum > 0) {
                    amount += valNum;
                }
            }

            const amountCell = row.insertCell();
            amountCell.classList.add('table-cell-amount');
            amountCell.textContent = getCurrencyString(amount);

            // Display up to 2 accounts sorted by highest absolute amount; append ", ..." if more than 2
            accountEntries.sort((a, b) => {
                const diff = b.absAmount - a.absAmount;
                if (diff !== 0) return diff;
                return a.accountNum - b.accountNum;
            });
            let accountsSummary = '';
            if (accountEntries.length <= 2) {
                accountsSummary = accountEntries.map(e => e.accountNum).join(', ');
            } else {
                accountsSummary = `${accountEntries.slice(0, 2).map(e => e.accountNum).join(', ')}, ...`;
            }

            const accountCell = row.insertCell();
            accountCell.classList.add('table-cell-accounts');
            accountCell.textContent = accountsSummary;

            // Add click listener to toggle detail foldout
            row.addEventListener(HTTP_EVENT_CLICK, () => this.toggleDetailRow(row, transaction, isDeleted));
        }

        if (this.pendingTxId != null) {
            const targetId = this.pendingTxId;
            this.pendingTxId = null;
            const entry = this.renderedTransactions.get(targetId);
            const row = this.transactionsTableBody.querySelector(
                `tr.transaction-row[data-tx-id="${targetId}"]`
            ) as HTMLTableRowElement | null;
            if (entry && row) {
                await this.toggleDetailRow(row, entry.transaction, entry.isDeleted, false);
                row.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
            } else {
                this.onTransactionSelected?.(null, true);
            }
        }
        this.applyReadOnlyState();
    }

    private collapseAllDetailRows(): void {
        if (this.activeEditor) {
            this.activeEditor.unmount();
            this.activeEditor = null;
        }
        const expandedRows = this.transactionsTableBody.querySelectorAll('.transaction-detail-row');
        expandedRows.forEach(r => r.remove());
        const rowElements = this.transactionsTableBody.querySelectorAll(`.transaction-row.${CLASS_EXPANDED}`);
        rowElements.forEach(r => r.classList.remove(CLASS_EXPANDED));
    }

    public async openTransaction(transactionId: number | null): Promise<void> {
        if (transactionId == null) {
            this.collapseAllDetailRows();
            return;
        }

        const row = this.transactionsTableBody.querySelector(
            `tr.transaction-row[data-tx-id="${transactionId}"]`
        ) as HTMLTableRowElement | null;
        if (row) {
            if (row.classList.contains(CLASS_EXPANDED)) {
                return;
            }
            const entry = this.renderedTransactions.get(transactionId);
            if (entry) {
                await this.toggleDetailRow(row, entry.transaction, entry.isDeleted, false);
                row.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
                return;
            }
        }

        this.pendingTxId = transactionId;
        await this.refresh();
    }

    private async toggleDetailRow(
        row: HTMLTableRowElement,
        transaction: accounting.ITransactionRowProto,
        isDeleted: boolean,
        notify: boolean = true
    ) {
        const nextRow = row.nextElementSibling as HTMLTableRowElement | null;
        if (nextRow && nextRow.classList.contains('transaction-detail-row')) {
            // Already expanded, collapse it
            this.collapseAllDetailRows();
            if (notify) {
                this.onTransactionSelected?.(null, false);
            }
            return;
        }

        // Collapse any other expanded rows to keep it clean
        this.collapseAllDetailRows();

        // Insert new detail row directly below the clicked row
        row.classList.add(CLASS_EXPANDED);
        const detailRow = this.transactionsTableBody.insertRow(row.rowIndex);
        detailRow.classList.add('transaction-detail-row');

        const detailCell = detailRow.insertCell();
        detailCell.colSpan = 5; // id, date, description, amount, account columns
        await this.renderReadOnlyDetail(detailCell, transaction, isDeleted);

        if (notify) {
            const txId = transaction.transactionId != null ? Number(transaction.transactionId) : null;
            this.onTransactionSelected?.(txId, false);
        }
    }

    private async renderReadOnlyDetail(
        detailCell: HTMLTableCellElement,
        transaction: accounting.ITransactionRowProto,
        isDeleted: boolean
    ): Promise<void> {
        detailCell.innerHTML = `<div class="transaction-detail-container loading"><p>Laddar detaljer...</p></div>`;

        try {
            const accountingManager = this.accountingManager;
            const filesManager = this.accountingManager.companyManager.getFilesManager();
            const accounts = await accountingManager.getAccounts(false);
            const accountsMap = new Map<number, string>();
            for (const acc of accounts) {
                if (acc.number != null) {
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
                const safeAccountName = escapeHtml(accountName);

                let debitText = '';
                let creditText = '';
                if (valNum > 0) {
                    debitText = getCurrencyString(valNum);
                } else {
                    creditText = getCurrencyString(-valNum);
                }

                splitRowsHtml += `
                    <tr>
                        <td><strong>${accountNum}</strong> - ${safeAccountName}</td>
                        <td class="text-right">${debitText}</td>
                        <td class="text-right">${creditText}</td>
                    </tr>
                `;
            }

            const isLocked = await accountingManager.isDateLocked(transaction.dateId ?? 0);
            const readOnly = this.isReadOnly();
            const isActionDisabled = isLocked || readOnly;
            const disableReason = readOnly ? I18n.t('ERROR_SUBSCRIPTION_REQUIRED') : I18n.t('ERROR_DATE_LOCKED');
            const txFiles = transaction.transactionId ? await filesManager.getFilesForTransaction(transaction.transactionId) : [];
            const bankingManager = this.accountingManager.companyManager.getBankingManager();
            const bankAccounts = await bankingManager.getAccounts();
            const coupledBankTx = transaction.transactionId
                ? await bankingManager.getBankTransactionsForAccountingTransaction(transaction.transactionId)
                : [];

            const transactionColumns = transaction.columns || {};
            const linkedBankAccounts = bankAccounts.filter(acc =>
                acc.accountingAccountNumber && transactionColumns[acc.accountingAccountNumber] !== undefined
            );

            let attachmentsHtml = '';
            if (txFiles.length > 0) {
                attachmentsHtml = txFiles.map(file => {
                    const thumbUrl = thumbnailToDataUrl(file.thumbnail as any);
                    const sizeKb = file.sizeBytes ? Math.round(Number(file.sizeBytes) / 1024) : 0;
                    const sizeText = sizeKb > 1024 ? `${(sizeKb / 1024).toFixed(1)} MB` : `${sizeKb} KB`;
                    const safeFileName = escapeHtml(file.name || '');
                    const displayFileName = safeFileName || 'Dokument';

                    return `
                        <div class="attachment-card" data-file-id="${file.fileId}">
                            ${thumbUrl ? `
                                <img class="attachment-thumb" src="${thumbUrl}" alt="${safeFileName}" title="${I18n.t('VIEW_DOCUMENT')}" />
                            ` : `
                                <div class="attachment-thumb" title="${I18n.t('VIEW_DOCUMENT')}">📄</div>
                            `}
                            <div class="attachment-info">
                                <span class="attachment-name" title="${safeFileName}">${displayFileName}</span>
                                <span class="attachment-size">${sizeText}</span>
                            </div>
                            ${!isDeleted && !isLocked ? `
                                <button type="button" class="attachment-delete-btn attachment-detach-btn" title="${I18n.t('DETACH_FILE')}" data-write-action>✕</button>
                            ` : ''}
                        </div>
                    `;
                }).join('');
            } else {
                attachmentsHtml = `<p class="text-muted text-muted-sm">${I18n.t('NO_ATTACHMENTS')}</p>`;
            }

            let bankTxHtml = '';
            if (coupledBankTx.length > 0) {
                const rowsHtml = coupledBankTx.map(item => {
                    const tx = item.transaction;
                    const dateStr = tx.dateId ? dateStringFromDateNumber(tx.dateId) : (tx.valueDateId ? dateStringFromDateNumber(tx.valueDateId) : '-');
                    const rawAmount = Number(tx.amount || 0);
                    const amountFormatted = getCurrencyString(rawAmount);
                    const amountClass = rawAmount >= 0 ? 'text-success font-semibold' : 'text-danger font-semibold';
                    const signPrefix = rawAmount > 0 ? '+' : '';
                    const accountDisplay = escapeHtml(item.accountName || item.bankName || `Konto ${item.accountId}`);
                    const safeTxText = escapeHtml(tx.text || '-');
                    const safeSwishSender = escapeHtml(tx.swishSender || '');
                    const safeBankTxId = escapeHtml(tx.bankTransactionId || '');

                    return `
                        <tr data-account-id="${item.accountId}" data-tx-id="${tx.transactionId}">
                            <td class="col-date"><span class="table-cell-date">${dateStr}</span></td>
                            <td class="col-account"><span class="text-secondary font-medium">${accountDisplay}</span></td>
                            <td class="col-description">
                                <div>${safeTxText}</div>
                                ${safeSwishSender ? `<div class="text-muted text-xs">Swish: ${safeSwishSender}</div>` : ''}
                                ${safeBankTxId ? `<div class="text-muted text-xs">Ref: ${safeBankTxId}</div>` : ''}
                            </td>
                            <td class="col-amount text-right ${amountClass}">${signPrefix}${amountFormatted}</td>
                            ${!isDeleted && !isLocked ? `
                                <td class="col-actions">
                                    <button type="button" class="attachment-delete-btn bank-tx-detach-btn" title="${I18n.t('DETACH_BANK_TRANSACTION') || 'Ta bort koppling'}" data-write-action>✕</button>
                                </td>
                            ` : ''}
                        </tr>
                    `;
                }).join('');

                bankTxHtml = `
                    <div class="table-responsive attached-bank-table-container">
                        <table class="table attached-bank-tx-table">
                            <thead>
                                <tr>
                                    <th class="col-date">${I18n.t('DATE') || 'Datum'}</th>
                                    <th class="col-account">${I18n.t('BANK_ACCOUNT') || 'Bankkonto'}</th>
                                    <th class="col-description">${I18n.t('TRANSACTION_TEXT') || 'Beskrivning / Referens'}</th>
                                    <th class="col-amount text-right">${I18n.t('AMOUNT') || 'Belopp'}</th>
                                    ${!isDeleted && !isLocked ? '<th class="col-actions"></th>' : ''}
                                </tr>
                            </thead>
                            <tbody>
                                ${rowsHtml}
                            </tbody>
                        </table>
                    </div>
                `;
            }

            detailCell.innerHTML = `
                <div class="transaction-detail-container">
                    <div class="transaction-detail-meta">
                        <div><strong>ID:</strong> ${transaction.transactionId ? formatTransactionId(transaction.transactionId) : 'Okänt'}</div>
                        ${transaction.cancelsTransactionId && transaction.cancelsTransactionId > 0 ? `<div><strong>${I18n.t('CANCELS_TRANSACTION')}</strong> ${formatTransactionId(transaction.cancelsTransactionId)}</div>` : ''}
                        <div><strong>Skapad:</strong> ${createdAtStr}</div>
                        <div><strong>Senast uppdaterad:</strong> ${updatedAtStr}</div>
                    </div>
                    <table class="transaction-detail-split-table">
                        <thead>
                            <tr>
                                <th>Konto</th>
                                <th class="text-right w-150">Debet</th>
                                <th class="text-right w-150">Kredit</th>
                            </tr>
                        </thead>
                        <tbody>
                            ${splitRowsHtml || '<tr><td colspan="3">Inga transaktionsrader hittades.</td></tr>'}
                        </tbody>
                    </table>

                    <div class="transaction-bank-tx-section">
                        <div class="attachments-header">
                            <h4>💳 ${I18n.t('COUPLED_BANK_TRANSACTIONS') || 'Kopplade bankhändelser'} (${coupledBankTx.length})</h4>
                            ${!isDeleted && !isLocked && linkedBankAccounts.length > 0 ? `
                                <button type="button" class="btn btn-secondary btn-sm btn-attach-bank-tx" data-write-action>
                                    <span>💳</span> ${I18n.t('COUPLE_BANK_TRANSACTIONS') || 'Koppla bankhändelser'}
                                </button>
                            ` : ''}
                        </div>
                        <div class="bank-tx-gallery">
                            ${coupledBankTx.length > 0 ? bankTxHtml : `<p class="text-muted text-muted-sm">${I18n.t('NO_COUPLED_BANK_TRANSACTIONS') || 'Inga bankhändelser kopplade.'}</p>`}
                        </div>
                    </div>

                    <div class="transaction-attachments-section">
                        <div class="attachments-header">
                            <h4>📎 ${I18n.t('ATTACHMENTS')} (${txFiles.length})</h4>
                            ${!isDeleted && !isLocked ? `
                                <button type="button" class="btn btn-secondary btn-sm attach-unassigned-btn" data-write-action>
                                    <span>📎</span> ${I18n.t('ATTACH_UNASSIGNED_RECEIPT')}
                                </button>
                            ` : ''}
                        </div>
                        <div class="attachment-gallery">
                            ${attachmentsHtml}
                        </div>
                        ${!isDeleted && !isLocked ? `
                            <div class="attachment-upload-box" data-write-action>
                                <span>➕ ${I18n.t('DROP_FILES_HERE')}</span>
                                <input type="file" class="attachment-file-input hidden" multiple accept="image/*,application/pdf" data-write-action />
                            </div>
                        ` : ''}
                    </div>

                    ${!isDeleted ? `
                        <div class="transaction-detail-actions">
                            <button type="button" class="btn btn-secondary btn-sm tx-edit-btn" data-write-action ${isActionDisabled ? `disabled title="${disableReason}"` : ''}>
                                <span class="btn-icon">✏️</span> <span>${I18n.t('EDIT')}</span>
                            </button>
                            <button type="button" class="btn btn-danger btn-sm tx-delete-btn" data-write-action ${isActionDisabled ? `disabled title="${disableReason}"` : ''}>
                                <span class="btn-icon">🗑️</span> <span>${I18n.t('DELETE')}</span>
                            </button>
                        </div>
                    ` : ''}
                </div>
            `;

            // Bind attachment card click events (view/download full document)
            const cards = detailCell.querySelectorAll('.attachment-card');
            cards.forEach(card => {
                const fileId = card.getAttribute('data-file-id');
                if (!fileId) return;

                const thumbEl = card.querySelector('.attachment-thumb');
                const nameEl = card.querySelector('.attachment-name');
                const deleteBtn = card.querySelector('.attachment-delete-btn');

                const openDownload = (e: Event) => {
                    e.stopPropagation();
                    try {
                        const url = filesManager.getViewFileUrl(fileId);
                        window.open(url, '_blank');
                    } catch (err: any) {
                        console.error("Failed to open file:", err);
                        alert(err?.message || I18n.t('ERROR_FILE_NOT_FOUND'));
                    }
                };

                if (thumbEl) thumbEl.addEventListener(HTTP_EVENT_CLICK, openDownload);
                if (nameEl) nameEl.addEventListener(HTTP_EVENT_CLICK, openDownload);

                if (deleteBtn) {
                    deleteBtn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                        e.stopPropagation();
                        if (this.isReadOnly()) return;
                        const confirmed = await showConfirmationDialog({
                            title: I18n.t('DETACH_FILE'),
                            message: I18n.t('CONFIRM_DETACH_FILE'),
                            confirmText: I18n.t('DETACH_FILE'),
                            cancelText: I18n.t('CANCEL')
                        });
                        if (!confirmed) return;

                        try {
                            await filesManager.setFileReference(fileId, {
                                type: files.ReferenceType.UNASSIGNED,
                                id: 0
                            });
                            await this.renderReadOnlyDetail(detailCell, transaction, isDeleted);
                        } catch (err: any) {
                            console.error("Failed to detach file from transaction:", err);
                            alert(err?.message || I18n.t('ERROR_SAVE_FAILED'));
                        }
                    });
                }
            });

            // Bind bank transaction detach events
            const bankDetachBtns = detailCell.querySelectorAll('.bank-tx-detach-btn');
            bankDetachBtns.forEach(btn => {
                btn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                    e.stopPropagation();
                    if (this.isReadOnly()) return;
                    const row = btn.closest('tr');
                    if (!row) return;
                    const accountId = Number(row.getAttribute('data-account-id') ?? 0);
                    const txId = Number(row.getAttribute('data-tx-id') ?? 0);
                    if (!txId) return;

                    const sameAccountCoupled = coupledBankTx.filter(
                        item => item.accountId === accountId && item.transaction.transactionId != null
                    );
                    const clickedItem = sameAccountCoupled.find(item => item.transaction.transactionId === txId);
                    const multiGlCount = clickedItem?.transaction.transactionIds?.length ?? 0;

                    let message = I18n.t('CONFIRM_DETACH_BANK_TRANSACTION') || 'Är du säker på att du vill ta bort kopplingen till denna bankhändelse?';
                    let idsToUnlink = [txId];
                    if (sameAccountCoupled.length > 1) {
                        message = I18n.t('CONFIRM_DETACH_BANK_TRANSACTIONS_GROUP', { count: sameAccountCoupled.length });
                        idsToUnlink = sameAccountCoupled.map(item => item.transaction.transactionId!);
                    } else if (multiGlCount > 1) {
                        message = I18n.t('CONFIRM_DETACH_BANK_TRANSACTION_MULTI_GL', { count: multiGlCount });
                    }

                    const confirmed = await showConfirmationDialog({
                        title: I18n.t('DETACH_BANK_TRANSACTION') || 'Ta bort koppling',
                        message,
                        confirmText: I18n.t('DETACH_BANK_TRANSACTION') || 'Ta bort koppling',
                        cancelText: I18n.t('CANCEL')
                    });
                    if (!confirmed) return;

                    try {
                        await bankingManager.unreconcile(accountId, idsToUnlink);
                        await this.renderReadOnlyDetail(detailCell, transaction, isDeleted);
                    } catch (err: any) {
                        console.error("Failed to detach bank transaction:", err);
                        alert(err?.message || I18n.t('ERROR_SAVE_FAILED'));
                    }
                });
            });

            // Bind single bank transaction attach button
            const attachBankBtn = detailCell.querySelector('.btn-attach-bank-tx') as HTMLButtonElement | null;
            if (attachBankBtn) {
                attachBankBtn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                    e.stopPropagation();
                    if (this.isReadOnly()) return;
                    const targets = linkedBankAccounts.map(acc => {
                        const val = transactionColumns[acc.accountingAccountNumber!];
                        const targetAmount = typeof val === 'number' ? val : (val as any)?.toNumber() || 0;
                        return {
                            bankAccount: acc,
                            targetAmount,
                        };
                    });

                    await showAttachBankTransactionsModal({
                        bankingManager,
                        targets,
                        existingSelected: coupledBankTx,
                        onConfirm: async (selectedList) => {
                            const txId = transaction.transactionId!;

                            // Group selected by accountId
                            const newSelectedByAccount = new Map<number, number[]>();
                            for (const item of selectedList) {
                                const accId = item.accountId ?? 0;
                                const list = newSelectedByAccount.get(accId) || [];
                                if (item.transaction.transactionId != null) {
                                    list.push(item.transaction.transactionId);
                                }
                                newSelectedByAccount.set(accId, list);
                            }

                            // Group previous by accountId
                            const prevSelectedByAccount = new Map<number, number[]>();
                            for (const item of coupledBankTx) {
                                const accId = item.accountId ?? 0;
                                const list = prevSelectedByAccount.get(accId) || [];
                                if (item.transaction.transactionId != null) {
                                    list.push(item.transaction.transactionId);
                                }
                                prevSelectedByAccount.set(accId, list);
                            }

                            const allInvolvedAccountIds = new Set<number>([
                                ...Array.from(newSelectedByAccount.keys()),
                                ...Array.from(prevSelectedByAccount.keys()),
                                ...linkedBankAccounts.map(a => a.accountId ?? 0)
                            ]);

                            for (const accId of allInvolvedAccountIds) {
                                const newIds = newSelectedByAccount.get(accId) || [];
                                const prevIds = prevSelectedByAccount.get(accId) || [];
                                const newIdSet = new Set(newIds);
                                const prevIdSet = new Set(prevIds);

                                const toReconcile = newIds.filter(id => !prevIdSet.has(id));
                                const toUnreconcile = prevIds.filter(id => !newIdSet.has(id));

                                if (toUnreconcile.length > 0) {
                                    try {
                                        await bankingManager.unreconcile(accId, toUnreconcile);
                                    } catch (err) {
                                        console.error("Failed to unreconcile bank transactions:", err);
                                    }
                                }

                                if (toReconcile.length > 0) {
                                    try {
                                        await bankingManager.reconcile(accId, toReconcile, [txId]);
                                    } catch (err) {
                                        console.error("Failed to reconcile bank transactions:", err);
                                    }
                                }
                            }

                            await this.renderReadOnlyDetail(detailCell, transaction, isDeleted);
                        }
                    });
                });
            }

            // Bind attachment uploader and unassigned selector
            if (!isDeleted && !isLocked) {
                const uploadBox = detailCell.querySelector('.attachment-upload-box') as HTMLElement | null;
                const fileInput = detailCell.querySelector('.attachment-file-input') as HTMLInputElement | null;
                const attachUnassignedBtn = detailCell.querySelector('.attach-unassigned-btn') as HTMLButtonElement | null;

                if (transaction.transactionId) {
                    const txId = transaction.transactionId;

                    if (attachUnassignedBtn) {
                        attachUnassignedBtn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                            e.stopPropagation();
                            if (this.isReadOnly()) return;
                            await showUnassignedFilesModal(filesManager, async (fileId) => {
                                await filesManager.setFileReference(fileId, {
                                    type: files.ReferenceType.TRANSACTION,
                                    id: txId
                                });
                                await this.renderReadOnlyDetail(detailCell, transaction, isDeleted);
                            });
                        });
                    }

                    if (uploadBox && fileInput) {
                        const handleFiles = async (filesList: FileList | null) => {
                            if (this.isReadOnly()) return;
                            if (!filesList || filesList.length === 0) return;
                            uploadBox.textContent = `⏳ ${I18n.t('UPLOADING')}...`;

                            for (let i = 0; i < filesList.length; i++) {
                                const file = filesList[i];
                                try {
                                    await filesManager.uploadFile(file, {
                                        type: files.ReferenceType.TRANSACTION,
                                        id: txId
                                    });
                                } catch (err: any) {
                                    console.error("Failed to upload file:", err);
                                    alert(err?.message || I18n.t('ERROR_UPLOAD_FAILED'));
                                }
                            }
                            await this.renderReadOnlyDetail(detailCell, transaction, isDeleted);
                        };

                        uploadBox.addEventListener(HTTP_EVENT_CLICK, (e) => {
                            e.stopPropagation();
                            if (this.isReadOnly()) return;
                            fileInput.click();
                        });

                        fileInput.addEventListener('change', (e) => {
                            e.stopPropagation();
                            if (this.isReadOnly()) {
                                fileInput.value = '';
                                return;
                            }
                            handleFiles(fileInput.files);
                        });

                        uploadBox.addEventListener('dragover', (e) => {
                            e.preventDefault();
                            e.stopPropagation();
                            if (this.isReadOnly()) return;
                            uploadBox.classList.add(CLASS_DRAGOVER);
                        });

                        uploadBox.addEventListener('dragleave', (e) => {
                            e.preventDefault();
                            e.stopPropagation();
                            uploadBox.classList.remove(CLASS_DRAGOVER);
                        });

                        uploadBox.addEventListener('drop', (e) => {
                            e.preventDefault();
                            e.stopPropagation();
                            uploadBox.classList.remove(CLASS_DRAGOVER);
                            if (this.isReadOnly()) return;
                            if (e.dataTransfer?.files) {
                                handleFiles(e.dataTransfer.files);
                            }
                        });
                    }
                }
            }

            if (!isDeleted && !isLocked) {
                const editBtn = detailCell.querySelector('.tx-edit-btn') as HTMLButtonElement | null;
                const deleteBtn = detailCell.querySelector('.tx-delete-btn') as HTMLButtonElement | null;

                if (deleteBtn) {
                    deleteBtn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                        e.stopPropagation();
                        if (this.isReadOnly()) return;
                        const confirmed = await showConfirmationDialog({
                            title: I18n.t('DELETE_TRANSACTION_CONFIRM_TITLE'),
                            message: I18n.t('DELETE_TRANSACTION_CONFIRM_MESSAGE'),
                            confirmText: I18n.t('DELETE_TRANSACTION_CONFIRM_BUTTON'),
                            cancelText: I18n.t('CANCEL')
                        });
                        if (!confirmed) return;

                        try {
                            await accountingManager.deleteTransaction(transaction.transactionId!);
                            await this.refresh();
                        } catch (err: any) {
                            console.error("Failed to delete transaction:", err);
                            alert(err?.message || I18n.t('ERROR_DELETE_FAILED'));
                        }
                    });
                }

                if (editBtn) {
                    editBtn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                        e.stopPropagation();
                        if (this.isReadOnly()) return;
                        await this.startEditingTransaction(detailCell, transaction, isDeleted);
                    });
                }
            }
            applyReadOnlyControlState(detailCell, readOnly);
        } catch (error) {
            console.error("Failed to load transaction details:", error);
            detailCell.innerHTML = `<div class="transaction-detail-container error"><p>Kunde inte ladda detaljer.</p></div>`;
        }
    }

    private hasAccountingChanges(draft: TransactionDraft, orig: accounting.ITransactionRowProto): boolean {
        if (draft.getDateId() !== (orig.dateId ?? 0)) return true;
        if ((draft.description ?? '').trim() !== (orig.description ?? '').trim()) return true;

        const draftCols = draft.toColumnsMap();
        const origCols = orig.columns || {};
        const draftKeys = Object.keys(draftCols);
        const origKeys = Object.keys(origCols).filter(k => {
            const v = origCols[Number(k)];
            const num = typeof v === 'number' ? v : (v as any)?.toNumber() || 0;
            return num !== 0;
        });

        if (draftKeys.length !== origKeys.length) return true;
        for (const k of draftKeys) {
            const numKey = Number(k);
            const draftVal = draftCols[numKey] || 0;
            const origValRaw = origCols[numKey];
            const origVal = typeof origValRaw === 'number' ? origValRaw : (origValRaw as any)?.toNumber() || 0;
            if (draftVal !== origVal) return true;
        }
        return false;
    }

    private async startEditingTransaction(
        detailCell: HTMLTableCellElement,
        transaction: accounting.ITransactionRowProto,
        isDeleted: boolean
    ): Promise<void> {
        if (this.isReadOnly()) return;
        if (this.activeEditor) {
            this.activeEditor.unmount();
            this.activeEditor = null;
        }

        const draft = TransactionDraft.fromProto(transaction);
        const accountingManager = this.accountingManager;
        const bankingManager = this.accountingManager.companyManager.getBankingManager();

        // Load existing coupled bank transactions for this transaction
        const existingLinked = transaction.transactionId
            ? await bankingManager.getBankTransactionsForAccountingTransaction(transaction.transactionId)
            : [];
        draft.attachedBankTransactions = existingLinked;

        detailCell.innerHTML = '';
        const editorContainer = document.createElement('div');
        editorContainer.className = 'tx-inline-editor-container';
        detailCell.appendChild(editorContainer);

        const editor = new TransactionEditor(
            accountingManager,
            draft,
            {
                mode: 'correction',
                showDate: true,
                showDescription: true,
                saveButtonTextKey: 'SAVE',
                renderFooter: true,
                allowCancel: true,
                beforeCommit: async (savedDraft) => {
                    if (this.hasAccountingChanges(savedDraft, transaction)) {
                        return await showConfirmationDialog({
                            title: I18n.t('EDIT_TRANSACTION_CONFIRM_TITLE'),
                            message: I18n.t('EDIT_TRANSACTION_CONFIRM_MESSAGE'),
                            confirmText: I18n.t('EDIT_TRANSACTION_CONFIRM_BUTTON'),
                            cancelText: I18n.t('CANCEL')
                        });
                    }
                    return true;
                },
                onSave: async (savedDraft) => {
                    let txId = transaction.transactionId!;
                    const hasAccChanges = this.hasAccountingChanges(savedDraft, transaction);
                    if (hasAccChanges) {
                        const updatedRow = await accountingManager.updateTransaction(transaction.transactionId!, savedDraft);
                        txId = updatedRow?.transactionId || transaction.transactionId!;
                    }

                    // Compare attached bank transactions per account against the original linked set.
                    // When accounting columns changed and bank links are unchanged, the backend's
                    // OnAccountingTransactionUpdated already migrated (or unlinked) 1:1, N:1, and 1:N links.
                    const prevByAccount = new Map<number, Set<number>>();
                    for (const prev of existingLinked) {
                        if (prev.transaction.transactionId != null) {
                            const accId = prev.accountId ?? 0;
                            const set = prevByAccount.get(accId) || new Set<number>();
                            set.add(prev.transaction.transactionId);
                            prevByAccount.set(accId, set);
                        }
                    }

                    const currByAccount = new Map<number, Set<number>>();
                    for (const curr of savedDraft.attachedBankTransactions) {
                        if (curr.transaction.transactionId != null) {
                            const accId = curr.accountId ?? 0;
                            const set = currByAccount.get(accId) || new Set<number>();
                            set.add(curr.transaction.transactionId);
                            currByAccount.set(accId, set);
                        }
                    }

                    const involvedAccounts = new Set<number>([
                        ...Array.from(prevByAccount.keys()),
                        ...Array.from(currByAccount.keys()),
                    ]);

                    for (const accId of involvedAccounts) {
                        const prevSet = prevByAccount.get(accId) || new Set<number>();
                        const currSet = currByAccount.get(accId) || new Set<number>();
                        const unchanged = prevSet.size === currSet.size && Array.from(prevSet).every(id => currSet.has(id));
                        if (unchanged && hasAccChanges) {
                            continue;
                        }

                        const toUnlink = Array.from(prevSet).filter(id => !currSet.has(id));
                        if (toUnlink.length > 0) {
                            try {
                                await bankingManager.unreconcile(accId, toUnlink);
                            } catch (unreconcileErr) {
                                console.error("Failed to unreconcile bank transactions:", unreconcileErr);
                            }
                        }

                        if (!unchanged && currSet.size > 0) {
                            try {
                                await bankingManager.reconcile(accId, Array.from(currSet), [txId]);
                            } catch (reconcileErr) {
                                console.error("Failed to reconcile bank transactions:", reconcileErr);
                            }
                        }
                    }

                    await this.refresh();
                },
                onCancel: () => {
                    this.renderReadOnlyDetail(detailCell, transaction, isDeleted);
                }
            }
        );

        this.activeEditor = editor;
        await editor.mount(editorContainer);
    }

    public updateYearDropdown(transactions: accounting.ITransactionRowProto[]): void {
        const yearsSet = new Set<number>();
        for (const transaction of transactions) {
            const year = getYearFromDateNumber(transaction.dateId ?? 0);
            if (year > 0) {
                yearsSet.add(year);
            }
        }

        const sortedYears = Array.from(yearsSet).sort((a, b) => b - a);
        const previousSelectedValue = this.yearSelect.value;

        this.yearSelect.innerHTML = '';

        const allOption = document.createElement('option');
        allOption.value = '0';
        allOption.textContent = I18n.t('ALL_YEARS');
        this.yearSelect.appendChild(allOption);

        for (const year of sortedYears) {
            const option = document.createElement('option');
            option.value = year.toString();
            option.textContent = year.toString();
            this.yearSelect.appendChild(option);
        }

        if (previousSelectedValue && (previousSelectedValue === '0' || sortedYears.includes(Number.parseInt(previousSelectedValue)))) {
            this.yearSelect.value = previousSelectedValue;
        } else {
            this.yearSelect.value = sortedYears.length > 0 ? sortedYears[0].toString() : '0';
        }
    }

    async refresh(): Promise<void> {
        if (this.pendingTxId == null && this.consumePendingTransactionId) {
            this.pendingTxId = this.consumePendingTransactionId();
        }
        if (this.activeEditor) {
            this.activeEditor.unmount();
            this.activeEditor = null;
        }
        const transactions = await this.accountingManager.getTransactions();
        this.updateYearDropdown(transactions);
        await this.updateTransactionsTable();
    }
}
