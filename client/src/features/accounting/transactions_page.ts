import { accounting, files } from "../../proto/compiled_proto.js";
import { PanelHandler, PageManager } from "../../core/pagemanager.js";
import { dateStringFromDateNumber, getYearFromDateNumber, getCurrencyString, showConfirmationDialog } from "../../core/utils.js";
import { AccountingManager } from "./accounting_manager.js";
import { I18n } from "../../core/i18n.js";
import { TransactionDraft } from "./add_transaction/transaction_draft.js";
import { TransactionEditor } from "./transaction_editor/transaction_editor.js";
import { thumbnailToDataUrl } from "../files/thumbnail_utils.js";
import { showUnassignedFilesModal } from "../files/unassigned_files_modal.js";

export class TransactionPage extends PanelHandler {
    private accountingManager: AccountingManager;
    private pageManager?: PageManager;
    private yearSelect: HTMLSelectElement;
    private filterTextInput: HTMLInputElement;
    private showDeletedToggle: HTMLInputElement;
    private transactionsTableBody: HTMLTableElement;
    private activeEditor: TransactionEditor | null = null;

    constructor(accountingManager: AccountingManager, pageManager?: PageManager) {
        super('transactions-panel');
        this.accountingManager = accountingManager;
        this.pageManager = pageManager;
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
            createBtn.addEventListener('click', () => {
                if (this.pageManager) {
                    this.pageManager.showPanel('add-transaction-panel');
                }
            });
        }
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

        if (this.yearSelect.options.length === 0) {
            this.updateYearDropdown(transactions);
        }
        const year = Number.parseInt(this.yearSelect.value);
        const textFilter = this.filterTextInput.value.toLowerCase();
        const showDeleted = this.showDeletedToggle ? this.showDeletedToggle.checked : false;

        // Build set of all cancelled transaction IDs
        const cancelledTransactionIds = new Set<number>();
        for (const tx of transactions) {
            const cancelsId = tx.cancelsTransactionId ?? 0;
            if (cancelsId > 0) {
                cancelledTransactionIds.add(cancelsId);
            }
        }

        //Clear table
        this.transactionsTableBody.innerHTML = '';

        //Add transactions
        for (const transaction of transactions) {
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
            if (isDeleted) {
                row.classList.add('cancelled');
            }

            const dateCell = row.insertCell();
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

            let amount: number = 0;
            const columns = transaction.columns || {};
            const accountNums: number[] = [];

            for (const [accountNumStr, value] of Object.entries(columns)) {
                const valNum = typeof value === 'number' ? value : (value as any).toNumber();
                if (valNum !== 0) {
                    accountNums.push(Number.parseInt(accountNumStr));
                }
                if (valNum > 0) {
                    amount += valNum;
                }
            }

            const amountCell = row.insertCell();
            amountCell.textContent = getCurrencyString(amount);

            // Display account numbers: <Account 1>, <Account 2> or <Account 1>, <Account 2>... if more than 2
            accountNums.sort((a, b) => a - b);
            let accountsSummary = '';
            if (accountNums.length <= 2) {
                accountsSummary = accountNums.join(', ');
            } else {
                accountsSummary = `${accountNums.slice(0, 2).join(', ')}...`;
            }

            const accountCell = row.insertCell();
            accountCell.textContent = accountsSummary;

            // Add click listener to toggle detail foldout
            row.addEventListener('click', () => this.toggleDetailRow(row, transaction, isDeleted));
        }
    }

    private async toggleDetailRow(row: HTMLTableRowElement, transaction: accounting.ITransactionRowProto, isDeleted: boolean) {
        const nextRow = row.nextElementSibling as HTMLTableRowElement | null;
        if (nextRow && nextRow.classList.contains('transaction-detail-row')) {
            // Already expanded, collapse it
            if (this.activeEditor) {
                this.activeEditor.unmount();
                this.activeEditor = null;
            }
            nextRow.remove();
            row.classList.remove('expanded');
            return;
        }

        // Collapse any other expanded rows to keep it clean
        if (this.activeEditor) {
            this.activeEditor.unmount();
            this.activeEditor = null;
        }
        const expandedRows = this.transactionsTableBody.querySelectorAll('.transaction-detail-row');
        expandedRows.forEach(r => r.remove());
        const rowElements = this.transactionsTableBody.querySelectorAll('.transaction-row.expanded');
        rowElements.forEach(r => r.classList.remove('expanded'));

        // Insert new detail row directly below the clicked row
        row.classList.add('expanded');
        const detailRow = this.transactionsTableBody.insertRow(row.rowIndex);
        detailRow.classList.add('transaction-detail-row');

        const detailCell = detailRow.insertCell();
        detailCell.colSpan = 4; // date, description, amount, account columns
        await this.renderReadOnlyDetail(detailCell, transaction, isDeleted);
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
                        <td style="text-align: right;">${debitText}</td>
                        <td style="text-align: right;">${creditText}</td>
                    </tr>
                `;
            }

            const isLocked = await accountingManager.isDateLocked(transaction.dateId ?? 0);
            const txFiles = transaction.transactionId ? await filesManager.getFilesForTransaction(transaction.transactionId) : [];

            let attachmentsHtml = '';
            if (txFiles.length > 0) {
                attachmentsHtml = txFiles.map(file => {
                    const thumbUrl = thumbnailToDataUrl(file.thumbnail as any);
                    const sizeKb = file.sizeBytes ? Math.round(Number(file.sizeBytes) / 1024) : 0;
                    const sizeText = sizeKb > 1024 ? `${(sizeKb / 1024).toFixed(1)} MB` : `${sizeKb} KB`;

                    return `
                        <div class="attachment-card" data-file-id="${file.fileId}">
                            ${thumbUrl ? `
                                <img class="attachment-thumb" src="${thumbUrl}" alt="${file.name || ''}" title="${I18n.t('VIEW_DOCUMENT')}" />
                            ` : `
                                <div class="attachment-thumb" title="${I18n.t('VIEW_DOCUMENT')}">📄</div>
                            `}
                            <div class="attachment-info">
                                <span class="attachment-name" title="${file.name || ''}">${file.name || 'Dokument'}</span>
                                <span class="attachment-size">${sizeText}</span>
                            </div>
                            ${!isDeleted && !isLocked ? `
                                <button type="button" class="attachment-delete-btn attachment-detach-btn" title="${I18n.t('DETACH_FILE')}">✕</button>
                            ` : ''}
                        </div>
                    `;
                }).join('');
            } else {
                attachmentsHtml = `<p class="text-muted" style="font-size: 0.85rem;">${I18n.t('NO_ATTACHMENTS')}</p>`;
            }

            detailCell.innerHTML = `
                <div class="transaction-detail-container">
                    <div class="transaction-detail-meta">
                        <div><strong>ID:</strong> ${transaction.transactionId ?? 'Okänt'}</div>
                        ${transaction.cancelsTransactionId && transaction.cancelsTransactionId > 0 ? `<div><strong>${I18n.t('CANCELS_TRANSACTION')}</strong> #${transaction.cancelsTransactionId}</div>` : ''}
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

                    <div class="transaction-attachments-section">
                        <div class="attachments-header">
                            <h4>📎 ${I18n.t('ATTACHMENTS')} (${txFiles.length})</h4>
                        </div>
                        <div class="attachment-gallery">
                            ${attachmentsHtml}
                        </div>
                        ${!isDeleted && !isLocked ? `
                            <div class="attachment-actions-row">
                                <div class="attachment-upload-box">
                                    <span>➕ ${I18n.t('DROP_FILES_HERE')}</span>
                                    <input type="file" class="attachment-file-input" style="display: none;" multiple accept="image/*,application/pdf" />
                                </div>
                                <button type="button" class="btn btn-secondary btn-sm attach-unassigned-btn">
                                    <span>📎 ${I18n.t('ATTACH_UNASSIGNED_RECEIPT')}</span>
                                </button>
                            </div>
                        ` : ''}
                    </div>

                    ${!isDeleted ? `
                        <div class="transaction-detail-actions">
                            <button type="button" class="btn btn-secondary btn-sm tx-edit-btn" ${isLocked ? `disabled title="${I18n.t('ERROR_DATE_LOCKED')}"` : ''}>
                                <span class="btn-icon">✏️</span> <span>${I18n.t('EDIT')}</span>
                            </button>
                            <button type="button" class="btn btn-danger btn-sm tx-delete-btn" ${isLocked ? `disabled title="${I18n.t('ERROR_DATE_LOCKED')}"` : ''}>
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

                if (thumbEl) thumbEl.addEventListener('click', openDownload);
                if (nameEl) nameEl.addEventListener('click', openDownload);

                if (deleteBtn) {
                    deleteBtn.addEventListener('click', async (e) => {
                        e.stopPropagation();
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

            // Bind attachment uploader and unassigned selector
            if (!isDeleted && !isLocked) {
                const uploadBox = detailCell.querySelector('.attachment-upload-box') as HTMLElement | null;
                const fileInput = detailCell.querySelector('.attachment-file-input') as HTMLInputElement | null;
                const attachUnassignedBtn = detailCell.querySelector('.attach-unassigned-btn') as HTMLButtonElement | null;

                if (transaction.transactionId) {
                    const txId = transaction.transactionId;

                    if (attachUnassignedBtn) {
                        attachUnassignedBtn.addEventListener('click', async (e) => {
                            e.stopPropagation();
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

                        uploadBox.addEventListener('click', (e) => {
                            e.stopPropagation();
                            fileInput.click();
                        });

                        fileInput.addEventListener('change', (e) => {
                            e.stopPropagation();
                            handleFiles(fileInput.files);
                        });

                        uploadBox.addEventListener('dragover', (e) => {
                            e.preventDefault();
                            e.stopPropagation();
                            uploadBox.classList.add('dragover');
                        });

                        uploadBox.addEventListener('dragleave', (e) => {
                            e.preventDefault();
                            e.stopPropagation();
                            uploadBox.classList.remove('dragover');
                        });

                        uploadBox.addEventListener('drop', (e) => {
                            e.preventDefault();
                            e.stopPropagation();
                            uploadBox.classList.remove('dragover');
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
                    deleteBtn.addEventListener('click', async (e) => {
                        e.stopPropagation();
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
                    editBtn.addEventListener('click', async (e) => {
                        e.stopPropagation();
                        await this.startEditingTransaction(detailCell, transaction, isDeleted);
                    });
                }
            }
        } catch (error) {
            console.error("Failed to load transaction details:", error);
            detailCell.innerHTML = `<div class="transaction-detail-container error"><p>Kunde inte ladda detaljer.</p></div>`;
        }
    }

    private async startEditingTransaction(
        detailCell: HTMLTableCellElement,
        transaction: accounting.ITransactionRowProto,
        isDeleted: boolean
    ): Promise<void> {
        if (this.activeEditor) {
            this.activeEditor.unmount();
            this.activeEditor = null;
        }

        const draft = TransactionDraft.fromProto(transaction);
        detailCell.innerHTML = '';
        const editorContainer = document.createElement('div');
        editorContainer.className = 'tx-inline-editor-container';
        detailCell.appendChild(editorContainer);

        const accountingManager = this.accountingManager;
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
                beforeCommit: async () => {
                    return await showConfirmationDialog({
                        title: I18n.t('EDIT_TRANSACTION_CONFIRM_TITLE'),
                        message: I18n.t('EDIT_TRANSACTION_CONFIRM_MESSAGE'),
                        confirmText: I18n.t('EDIT_TRANSACTION_CONFIRM_BUTTON'),
                        cancelText: I18n.t('CANCEL')
                    });
                },
                onSave: async (savedDraft) => {
                    await accountingManager.updateTransaction(transaction.transactionId!, savedDraft);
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
            this.yearSelect.value = '0';
        }
    }

    async refresh(): Promise<void> {
        if (this.activeEditor) {
            this.activeEditor.unmount();
            this.activeEditor = null;
        }
        const transactions = await this.accountingManager.getTransactions(true);
        this.updateYearDropdown(transactions);
        await this.updateTransactionsTable();
    }
}
