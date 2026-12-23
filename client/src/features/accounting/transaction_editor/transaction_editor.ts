import { AccountingManager } from "../accounting_manager.js";
import { I18n } from "../../../core/i18n.js";
import { TransactionDraft, AccountMutation } from "../add_transaction/transaction_draft.js";
import { AccountCombobox, AccountItem } from "../add_transaction/account_combobox.js";
import { showUnassignedFilesModal } from "../../files/unassigned_files_modal.js";
import { showAttachBankTransactionsModal } from "../../banking/attach_bank_transactions_modal.js";
import { thumbnailToDataUrl } from "../../files/thumbnail_utils.js";
import { dateStringFromDateNumber, getCurrencyString } from "../../../core/utils.js";
import { files, banking } from "../../../proto/compiled_proto.js";
import { HTTP_EVENT_CLICK, CLASS_HIDDEN, CLASS_DRAGOVER } from "../../../core/common.js";
import { isReadOnlyMode, applyReadOnlyControlState } from "../../../core/read_only.js";

function formatFileSize(bytes?: number | any): string {
    const num = Number(bytes || 0);
    if (!num || num === 0) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB'];
    const i = Math.floor(Math.log(num) / Math.log(k));
    return parseFloat((num / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
}

export interface TransactionEditorOptions {
    mode?: 'create' | 'initial_balance' | 'correction';
    requireChangesToSave?: boolean;
    showDate?: boolean;               // default true
    showDescription?: boolean;        // default true
    showAttachments?: boolean;        // default true when not initial_balance
    showBankTransactions?: boolean;   // default true when not initial_balance
    defaultDescription?: string;       // e.g. "Ingående balans"
    warningBannerHtml?: string;        // Optional alert HTML
    renderFooter?: boolean;            // default true
    saveButtonTextKey?: string;        // default 'BOOK_TRANSACTION'
    cancelButtonTextKey?: string;      // default 'CANCEL'
    allowCancel?: boolean;             // default true
    beforeCommit?: (draft: TransactionDraft) => Promise<boolean>;
    onSave?: (draft: TransactionDraft) => Promise<void>;
    onCancel?: () => void;
    onChange?: () => void;
}

export class TransactionEditor {
    private accountingManager: AccountingManager;
    private options: TransactionEditorOptions;
    private container: HTMLElement | null = null;
    private draft: TransactionDraft;
    private initialDraft: TransactionDraft;
    private accounts: AccountItem[] = [];
    private bankAccounts: banking.IBankAccountProto[] = [];
    private accountsLoaded: boolean = false;
    private comboboxes: AccountCombobox[] = [];

    private dateInput: HTMLInputElement | null = null;
    private descInput: HTMLInputElement | null = null;
    private tbody: HTMLTableSectionElement | null = null;
    private totalDebitEl: HTMLElement | null = null;
    private totalCreditEl: HTMLElement | null = null;
    private balanceBadgeEl: HTMLElement | null = null;
    private saveButton: HTMLButtonElement | null = null;
    private cancelButton: HTMLButtonElement | null = null;
    private statusMessageEl: HTMLElement | null = null;

    private attachmentsGalleryEl: HTMLElement | null = null;
    private attachmentsCountEl: HTMLElement | null = null;
    private uploadBox: HTMLElement | null = null;
    private fileInput: HTMLInputElement | null = null;
    private attachUnassignedBtn: HTMLButtonElement | null = null;

    private bankTxSectionEl: HTMLElement | null = null;
    private bankTxGalleryEl: HTMLElement | null = null;
    private bankTxCountEl: HTMLElement | null = null;
    private bankTxActionsEl: HTMLElement | null = null;

    constructor(accountingManager: AccountingManager, draft: TransactionDraft, options: TransactionEditorOptions) {
        this.accountingManager = accountingManager;
        this.draft = draft;
        this.initialDraft = draft.clone();
        this.options = {
            showDate: true,
            showDescription: true,
            showAttachments: options.mode !== 'initial_balance',
            showBankTransactions: options.mode !== 'initial_balance',
            renderFooter: true,
            allowCancel: true,
            saveButtonTextKey: 'BOOK_TRANSACTION',
            cancelButtonTextKey: 'CANCEL',
            ...options
        };

        if (this.options.defaultDescription && !this.draft.description) {
            this.draft.description = this.options.defaultDescription;
            this.initialDraft.description = this.options.defaultDescription;
        }
    }


    setDraft(draft: TransactionDraft): void {
        this.draft = draft;
        this.initialDraft = draft.clone();
        if (this.options.defaultDescription && !this.draft.description) {
            this.draft.description = this.options.defaultDescription;
            this.initialDraft.description = this.options.defaultDescription;
        }
        if (this.container) {
            this.render();
        }
    }

    getDraft(): TransactionDraft {
        return this.draft;
    }

    async mount(container: HTMLElement): Promise<void> {
        this.container = container;
        if (!this.accountsLoaded) {
            await this.loadAccounts();
        }
        this.render();
    }

    unmount(): void {
        this.destroyComboboxes();
        if (this.container) {
            this.container.innerHTML = '';
        }
        this.container = null;
    }

    private destroyComboboxes(): void {
        this.comboboxes.forEach(cb => cb.destroy());
        this.comboboxes = [];
    }

    private lockedUntilDateId: number = 0;

    private isReadOnly(): boolean {
        return isReadOnlyMode(this.accountingManager.companyManager?.getCompanyId?.() ?? undefined);
    }

    validate(): { valid: boolean; error?: string } {
        if (!this.draft) {
            return { valid: false, error: I18n.t('ERROR_INVALID_TRANSACTION') };
        }

        if (this.options.showDate) {
            if (!this.draft.date || this.draft.getDateId() === 0) {
                return { valid: false, error: I18n.t('ERROR_DATE_REQUIRED') };
            }
            if (this.lockedUntilDateId > 0 && this.draft.getDateId() <= this.lockedUntilDateId) {
                return { valid: false, error: I18n.t('ERROR_DATE_LOCKED') };
            }
        }

        if (this.options.showDescription) {
            if (!this.draft.description || this.draft.description.trim() === '') {
                return { valid: false, error: I18n.t('ERROR_DESCRIPTION_REQUIRED') };
            }
        }

        const nonZeroMutations = this.draft.mutations.filter(m => (m.debit > 0 || m.credit > 0) && m.accountNumber);
        if (nonZeroMutations.length < 2) {
            return { valid: false, error: I18n.t('ERROR_MIN_ROWS_REQUIRED') };
        }

        for (let i = 0; i < this.draft.mutations.length; i++) {
            const m = this.draft.mutations[i];
            const rowNumber = i + 1;

            if (m.debit > 0 || m.credit > 0 || m.accountNumber) {
                if (!m.accountNumber) {
                    return { valid: false, error: `${I18n.t('ROW')} ${rowNumber}: ${I18n.t('ERROR_ACCOUNT_REQUIRED')}` };
                }

                if ((m.debit <= 0 && m.credit <= 0) || (m.debit > 0 && m.credit > 0)) {
                    return { valid: false, error: `${I18n.t('ROW')} ${rowNumber}: ${I18n.t('ERROR_AMOUNT_REQUIRED')}` };
                }
            }
        }

        if (!this.draft.isBalanced) {
            return { valid: false, error: I18n.t('ERROR_NOT_BALANCED') };
        }

        // Validate that attached bank transactions match the mutation amounts
        if (this.draft.attachedBankTransactions && this.draft.attachedBankTransactions.length > 0) {
            const attachedByAccount = new Map<number, number>();
            const sharedMultiGlAccounts = new Set<number>();
            for (const item of this.draft.attachedBankTransactions) {
                const accId = item.accountId;
                const bankAcc = this.bankAccounts.find(a => a.accountId === accId);
                const accNum = bankAcc?.accountingAccountNumber;
                if (accNum) {
                    if ((item.transaction.transactionIds?.length ?? 0) > 1) {
                        sharedMultiGlAccounts.add(accNum);
                    }
                    attachedByAccount.set(accNum, (attachedByAccount.get(accNum) || 0) + Number(item.transaction.amount || 0));
                }
            }

            for (const [accNum, bankSum] of attachedByAccount.entries()) {
                // Skip single-voucher equality check for shared 1:N bank events; the backend validates the full group on save.
                if (sharedMultiGlAccounts.has(accNum)) {
                    continue;
                }
                const mutationNet = this.getNetMutationAmountForAccount(accNum);
                if (bankSum !== mutationNet) {
                    return {
                        valid: false,
                        error: I18n.t('ERROR_BANK_TX_SUM_MISMATCH', { account: accNum })
                    };
                }
            }
        }

        return { valid: true };
    }

    private getMinDateString(): string {
        if (this.lockedUntilDateId <= 0) return '';
        const year = Math.floor(this.lockedUntilDateId / 10000);
        const month = Math.floor((this.lockedUntilDateId % 10000) / 100) - 1;
        const day = this.lockedUntilDateId % 100;
        const d = new Date(year, month, day);
        d.setDate(d.getDate() + 1);
        const y = d.getFullYear();
        const m = (d.getMonth() + 1).toString().padStart(2, '0');
        const dayStr = d.getDate().toString().padStart(2, '0');
        return `${y}-${m}-${dayStr}`;
    }

    private async loadAccounts(): Promise<void> {
        try {
            const [list, settings, bankAccounts] = await Promise.all([
                this.accountingManager.getChartOfAccounts(),
                this.accountingManager.getSettings(),
                this.accountingManager.companyManager.getBankingManager().getAccounts()
            ]);
            this.lockedUntilDateId = settings?.lockedUntilDateId || 0;
            this.accounts = (list || [])
                .filter(a => a.number !== null && a.number !== undefined && !a.disabled)
                .map(a => ({
                    number: a.number!,
                    name: a.name || `Konto ${a.number}`,
                    description: a.description || ''
                }))
                .sort((a, b) => a.number - b.number);
            this.bankAccounts = bankAccounts || [];
            this.accountsLoaded = true;
        } catch (e) {
            console.error("Failed to load chart of accounts, settings, or bank accounts:", e);
            this.accounts = [];
            this.bankAccounts = [];
        }
    }

    private render(): void {
        if (!this.container) return;

        this.destroyComboboxes();

        const warningHtml = this.options.warningBannerHtml
            ? `<div class="editor-warning-banner">${this.options.warningBannerHtml}</div>`
            : '';

        const minDate = this.getMinDateString();
        const minAttr = minDate ? `min="${minDate}"` : '';

        let metaGridHtml = '';
        if (this.options.showDate || this.options.showDescription) {
            metaGridHtml = `
                <div class="transaction-meta-grid">
                    ${this.options.showDate ? `
                        <div class="form-group">
                            <label for="tx-editor-date" data-i18n="TRANSACTION_DATE">${I18n.t('TRANSACTION_DATE')}</label>
                            <input type="date" id="tx-editor-date" class="form-input" value="${this.draft.date}" ${minAttr} data-write-action />
                        </div>
                    ` : ''}
                    ${this.options.showDescription ? `
                        <div class="form-group flex-grow">
                            <label for="tx-editor-desc" data-i18n="TRANSACTION_DESCRIPTION">${I18n.t('TRANSACTION_DESCRIPTION')}</label>
                            <input type="text" id="tx-editor-desc" class="form-input" placeholder="${I18n.t('TRANSACTION_DESCRIPTION_PLACEHOLDER')}" value="${this.draft.description}" data-write-action />
                        </div>
                    ` : ''}
                </div>
            `;
        }

        this.container.innerHTML = `
            <div class="transaction-editor-wrapper">
                ${warningHtml}
                ${metaGridHtml}

                <div class="transaction-mutations-section">
                    <table class="transaction-mutations-table">
                        <thead>
                            <tr>
                                <th class="w-45" data-i18n="ACCOUNT">${I18n.t('ACCOUNT')}</th>
                                <th class="w-25 text-right" data-i18n="DEBIT">${I18n.t('DEBIT')}</th>
                                <th class="w-25 text-right" data-i18n="CREDIT">${I18n.t('CREDIT')}</th>
                                <th class="w-5 text-center"></th>
                            </tr>
                        </thead>
                        <tbody id="tx-editor-mutations-body"></tbody>
                    </table>

                    <div class="mutations-action-bar">
                        <button type="button" id="tx-editor-add-row-btn" class="btn btn-secondary btn-sm" data-write-action>
                            <span class="btn-icon">+</span> <span data-i18n="ADD_ROW">${I18n.t('ADD_ROW')}</span>
                        </button>
                    </div>
                </div>

                ${this.options.showAttachments ? `
                    <div class="transaction-attachments-section" id="tx-editor-attachments-section">
                        <div class="attachments-header">
                            <h4>📎 <span data-i18n="ATTACHMENTS">${I18n.t('ATTACHMENTS')}</span> (<span id="tx-editor-attachments-count">0</span>)</h4>
                            <button type="button" id="tx-editor-attach-unassigned-btn" class="btn btn-secondary btn-sm attach-unassigned-btn" data-write-action>
                                <span>📎</span> <span data-i18n="ATTACH_UNASSIGNED_RECEIPT">${I18n.t('ATTACH_UNASSIGNED_RECEIPT')}</span>
                            </button>
                        </div>
                        <div class="attachment-gallery" id="tx-editor-attachments-gallery"></div>
                        <div class="attachment-upload-box" id="tx-editor-upload-box" data-write-action>
                            <span>➕ <span data-i18n="DROP_FILES_HERE">${I18n.t('DROP_FILES_HERE')}</span></span>
                            <input type="file" id="tx-editor-file-input" class="attachment-file-input hidden" multiple accept="image/*,application/pdf" data-write-action />
                        </div>
                    </div>
                ` : ''}

                ${this.options.showBankTransactions ? `
                    <div class="transaction-bank-tx-section hidden" id="tx-editor-bank-tx-section">
                        <div class="attachments-header">
                            <h4>💳 <span data-i18n="COUPLED_BANK_TRANSACTIONS">${I18n.t('COUPLED_BANK_TRANSACTIONS') || 'Kopplade bankhändelser'}</span> (<span id="tx-editor-bank-tx-count">0</span>)</h4>
                            <div id="tx-editor-bank-tx-actions"></div>
                        </div>
                        <div class="bank-tx-gallery" id="tx-editor-bank-tx-gallery"></div>
                    </div>
                ` : ''}

                ${this.options.renderFooter ? `
                    <div id="tx-editor-status-message" class="tx-status-message hidden"></div>

                    <div class="transaction-footer-bar">
                        <div class="transaction-totals-group">
                            <div class="total-item">
                                <span class="total-label" data-i18n="SUM_DEBIT">${I18n.t('SUM_DEBIT')}:</span>
                                <span id="tx-editor-total-debit" class="total-value">0,00 kr</span>
                            </div>
                            <div class="total-item">
                                <span class="total-label" data-i18n="SUM_CREDIT">${I18n.t('SUM_CREDIT')}:</span>
                                <span id="tx-editor-total-credit" class="total-value">0,00 kr</span>
                            </div>
                            <div id="tx-editor-balance-badge" class="balance-badge unbalanced">
                                <span class="badge-icon">●</span> <span class="badge-text">${I18n.t('UNBALANCED')}</span>
                            </div>
                        </div>

                        <div class="transaction-actions-group">
                            ${this.options.allowCancel ? `
                                <button type="button" id="tx-editor-cancel-btn" class="btn btn-secondary">
                                     ${I18n.t(this.options.cancelButtonTextKey || 'CANCEL')}
                                </button>
                            ` : ''}
                            <button type="button" id="tx-editor-save-btn" class="btn btn-primary" disabled data-write-action>
                                ${I18n.t(this.options.saveButtonTextKey || 'BOOK_TRANSACTION')}
                            </button>
                        </div>
                    </div>
                ` : ''}
            </div>
        `;

        this.bindElements();
        this.attachEventListeners();
        this.renderMutationRows();
        this.renderAttachments();
        this.renderBankTransactions();
        this.updateSummary();
        applyReadOnlyControlState(this.container, this.isReadOnly());
    }

    private bindElements(): void {
        if (!this.container) return;

        this.dateInput = this.container.querySelector('#tx-editor-date');
        this.descInput = this.container.querySelector('#tx-editor-desc');
        this.tbody = this.container.querySelector('#tx-editor-mutations-body');
        this.totalDebitEl = this.container.querySelector('#tx-editor-total-debit');
        this.totalCreditEl = this.container.querySelector('#tx-editor-total-credit');
        this.balanceBadgeEl = this.container.querySelector('#tx-editor-balance-badge');
        this.saveButton = this.container.querySelector('#tx-editor-save-btn');
        this.cancelButton = this.container.querySelector('#tx-editor-cancel-btn');
        this.statusMessageEl = this.container.querySelector('#tx-editor-status-message');

        if (this.options.showAttachments) {
            this.attachmentsGalleryEl = this.container.querySelector('#tx-editor-attachments-gallery');
            this.attachmentsCountEl = this.container.querySelector('#tx-editor-attachments-count');
            this.uploadBox = this.container.querySelector('#tx-editor-upload-box');
            this.fileInput = this.container.querySelector('#tx-editor-file-input');
            this.attachUnassignedBtn = this.container.querySelector('#tx-editor-attach-unassigned-btn');
        }

        if (this.options.showBankTransactions) {
            this.bankTxSectionEl = this.container.querySelector('#tx-editor-bank-tx-section');
            this.bankTxGalleryEl = this.container.querySelector('#tx-editor-bank-tx-gallery');
            this.bankTxCountEl = this.container.querySelector('#tx-editor-bank-tx-count');
            this.bankTxActionsEl = this.container.querySelector('#tx-editor-bank-tx-actions');
        }
    }

    private renderAttachments(): void {
        if (!this.attachmentsGalleryEl || !this.options.showAttachments) return;

        const totalCount = this.draft.pendingFiles.length + this.draft.attachedUnassignedFiles.length;
        if (this.attachmentsCountEl) {
            this.attachmentsCountEl.textContent = String(totalCount);
        }

        if (totalCount === 0) {
            this.attachmentsGalleryEl.innerHTML = `<p class="text-muted text-muted-sm">${I18n.t('NO_ATTACHMENTS')}</p>`;
            return;
        }

        const filesManager = this.accountingManager.companyManager.getFilesManager();
        let html = '';

        // 1. Attached existing unassigned files from inbox
        for (let i = 0; i < this.draft.attachedUnassignedFiles.length; i++) {
            const file = this.draft.attachedUnassignedFiles[i];
            const thumbUrl = thumbnailToDataUrl(file.thumbnail);
            const sizeText = formatFileSize(file.sizeBytes);
            const fileName = file.name || 'Dokument';

            html += `
                <div class="attachment-card" data-unassigned-idx="${i}">
                    ${thumbUrl ? `
                        <img class="attachment-thumb" src="${thumbUrl}" alt="${fileName}" title="${I18n.t('VIEW_DOCUMENT')}" />
                    ` : `
                        <div class="attachment-thumb" title="${I18n.t('VIEW_DOCUMENT')}">📄</div>
                    `}
                    <div class="attachment-info">
                        <span class="attachment-name" title="${fileName}">${fileName}</span>
                        <span class="attachment-size">${sizeText}</span>
                    </div>
                    <button type="button" class="attachment-delete-btn attachment-detach-btn" data-unassigned-idx="${i}" title="${I18n.t('DETACH_FILE')}" data-write-action>✕</button>
                </div>
            `;
        }

        // 2. Pending newly uploaded files
        for (let i = 0; i < this.draft.pendingFiles.length; i++) {
            const file = this.draft.pendingFiles[i];
            const isImg = file.type.startsWith('image/');
            const sizeText = formatFileSize(file.size);
            const fileName = file.name;

            html += `
                <div class="attachment-card" data-pending-idx="${i}">
                    ${isImg ? `
                        <img class="attachment-thumb" src="${URL.createObjectURL(file)}" alt="${fileName}" title="${I18n.t('VIEW_DOCUMENT')}" />
                    ` : `
                        <div class="attachment-thumb" title="${I18n.t('VIEW_DOCUMENT')}">📄</div>
                    `}
                    <div class="attachment-info">
                        <span class="attachment-name" title="${fileName}">${fileName}</span>
                        <span class="attachment-size">${sizeText} (ny)</span>
                    </div>
                    <button type="button" class="attachment-delete-btn attachment-remove-pending-btn" data-pending-idx="${i}" title="${I18n.t('CANCEL')}" data-write-action>✕</button>
                </div>
            `;
        }

        this.attachmentsGalleryEl.innerHTML = html;

        // Bind clicks to view or delete
        const cards = this.attachmentsGalleryEl.querySelectorAll('.attachment-card');
        cards.forEach(card => {
            const unassignedIdx = card.getAttribute('data-unassigned-idx');
            const pendingIdx = card.getAttribute('data-pending-idx');
            const detachBtn = card.querySelector('.attachment-delete-btn') as HTMLButtonElement | null;
            const thumbEl = card.querySelector('.attachment-thumb');
            const nameEl = card.querySelector('.attachment-name');

            if (unassignedIdx !== null) {
                const idx = parseInt(unassignedIdx, 10);
                const file = this.draft.attachedUnassignedFiles[idx];
                const openViewer = (e: Event) => {
                    e.stopPropagation();
                    if (file && file.fileId !== undefined && file.fileId !== null) {
                        try {
                            const url = filesManager.getViewFileUrl(file.fileId);
                            window.open(url, '_blank');
                        } catch (err: any) {
                            console.error("Failed to open file:", err);
                        }
                    }
                };
                if (thumbEl) thumbEl.addEventListener(HTTP_EVENT_CLICK, openViewer);
                if (nameEl) nameEl.addEventListener(HTTP_EVENT_CLICK, openViewer);

                if (detachBtn) {
                    detachBtn.addEventListener(HTTP_EVENT_CLICK, (e) => {
                        e.stopPropagation();
                        if (this.isReadOnly()) return;
                        this.draft.attachedUnassignedFiles.splice(idx, 1);
                        this.renderAttachments();
                        this.notifyChange();
                    });
                }
            } else if (pendingIdx !== null) {
                const idx = parseInt(pendingIdx, 10);
                const file = this.draft.pendingFiles[idx];
                const openViewer = (e: Event) => {
                    e.stopPropagation();
                    if (file) {
                        const url = URL.createObjectURL(file);
                        window.open(url, '_blank');
                    }
                };
                if (thumbEl) thumbEl.addEventListener(HTTP_EVENT_CLICK, openViewer);
                if (nameEl) nameEl.addEventListener(HTTP_EVENT_CLICK, openViewer);

                if (detachBtn) {
                    detachBtn.addEventListener(HTTP_EVENT_CLICK, (e) => {
                        e.stopPropagation();
                        if (this.isReadOnly()) return;
                        this.draft.pendingFiles.splice(idx, 1);
                        this.renderAttachments();
                        this.notifyChange();
                    });
                }
            }
        });
        applyReadOnlyControlState(this.attachmentsGalleryEl, this.isReadOnly());
    }

    private attachEventListeners(): void {
        if (!this.container) return;

        if (this.dateInput) {
            this.dateInput.addEventListener('change', () => {
                this.draft.date = this.dateInput?.value || '';
                this.notifyChange();
            });
        }

        if (this.descInput) {
            this.descInput.addEventListener('input', () => {
                this.draft.description = this.descInput?.value || '';
                this.notifyChange();
            });
        }

        const addRowBtn = this.container.querySelector('#tx-editor-add-row-btn');
        if (addRowBtn) {
            addRowBtn.addEventListener(HTTP_EVENT_CLICK, () => this.addNewRowWithAutoBalance());
        }

        if (this.cancelButton && this.options.onCancel) {
            this.cancelButton.addEventListener(HTTP_EVENT_CLICK, () => this.options.onCancel!());
        }

        if (this.saveButton) {
            this.saveButton.addEventListener(HTTP_EVENT_CLICK, () => this.handleSave());
        }

        if (this.options.showAttachments) {
            if (this.attachUnassignedBtn) {
                this.attachUnassignedBtn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                    e.stopPropagation();
                    if (this.isReadOnly()) return;
                    const filesManager = this.accountingManager.companyManager.getFilesManager();
                    await showUnassignedFilesModal(filesManager, async (fileId) => {
                        const unassignedList = await filesManager.getUnassignedFiles();
                        const selectedFile = unassignedList.find(f => String(f.fileId) === String(fileId));
                        if (selectedFile) {
                            const alreadyAttached = this.draft.attachedUnassignedFiles.some(f => String(f.fileId) === String(selectedFile.fileId));
                            if (!alreadyAttached) {
                                this.draft.attachedUnassignedFiles.push(selectedFile);
                                this.renderAttachments();
                                this.notifyChange();
                            }
                        }
                    });
                });
            }

            if (this.uploadBox && this.fileInput) {
                const handleFiles = (filesList: FileList | null) => {
                    if (this.isReadOnly()) return;
                    if (!filesList || filesList.length === 0) return;
                    for (let i = 0; i < filesList.length; i++) {
                        this.draft.pendingFiles.push(filesList[i]);
                    }
                    this.renderAttachments();
                    this.notifyChange();
                };

                this.uploadBox.addEventListener(HTTP_EVENT_CLICK, (e) => {
                    e.stopPropagation();
                    if (this.isReadOnly()) return;
                    this.fileInput?.click();
                });

                this.fileInput.addEventListener('change', (e) => {
                    e.stopPropagation();
                    if (this.isReadOnly()) {
                        if (this.fileInput) this.fileInput.value = '';
                        return;
                    }
                    handleFiles(this.fileInput?.files || null);
                    if (this.fileInput) this.fileInput.value = '';
                });

                this.uploadBox.addEventListener('dragover', (e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    if (this.isReadOnly()) return;
                    this.uploadBox?.classList.add(CLASS_DRAGOVER);
                });

                this.uploadBox.addEventListener('dragleave', (e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    this.uploadBox?.classList.remove(CLASS_DRAGOVER);
                });

                this.uploadBox.addEventListener('drop', (e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    this.uploadBox?.classList.remove(CLASS_DRAGOVER);
                    if (this.isReadOnly()) return;
                    if (e.dataTransfer?.files) {
                        handleFiles(e.dataTransfer.files);
                    }
                });
            }
        }

        // Delegated event listener on container for bank and file actions
        this.container.addEventListener(HTTP_EVENT_CLICK, async (e) => {
            const target = e.target as HTMLElement | null;
            if (!target) return;

            // Handle Attach Bank Transaction Button
            const attachBankBtn = target.closest('.btn-attach-bank-tx') as HTMLButtonElement | null;
            if (attachBankBtn) {
                e.stopPropagation();
                if (this.isReadOnly()) return;
                const coupledAccounts = this.getCoupledBankAccounts();
                if (coupledAccounts.length === 0) return;

                const targets = coupledAccounts.map(acc => ({
                    bankAccount: acc,
                    targetAmount: this.getNetMutationAmountForAccount(acc.accountingAccountNumber!)
                }));

                await showAttachBankTransactionsModal({
                    bankingManager: this.accountingManager.companyManager.getBankingManager(),
                    targets,
                    existingSelected: this.draft.attachedBankTransactions,
                    onConfirm: (selectedList) => {
                        this.draft.attachedBankTransactions = selectedList;
                        this.renderBankTransactions();
                        this.notifyChange();
                    }
                });
                return;
            }

            // Handle Attach Unassigned File / Receipt Button
            const attachFileBtn = target.closest('.attach-unassigned-btn, #tx-editor-attach-unassigned-btn') as HTMLButtonElement | null;
            if (attachFileBtn) {
                e.stopPropagation();
                if (this.isReadOnly()) return;
                const filesManager = this.accountingManager.companyManager.getFilesManager();
                await showUnassignedFilesModal(filesManager, async (fileId) => {
                    const unassignedList = await filesManager.getUnassignedFiles();
                    const selectedFile = unassignedList.find(f => String(f.fileId) === String(fileId));
                    if (selectedFile) {
                        const alreadyAttached = this.draft.attachedUnassignedFiles.some(f => String(f.fileId) === String(selectedFile.fileId));
                        if (!alreadyAttached) {
                            this.draft.attachedUnassignedFiles.push(selectedFile);
                            this.renderAttachments();
                            this.notifyChange();
                        }
                    }
                });
                return;
            }

            // Handle Detach Bank Transaction Button
            const detachBtn = target.closest('.btn-detach-bank-tx') as HTMLButtonElement | null;
            if (detachBtn) {
                e.stopPropagation();
                if (this.isReadOnly()) return;
                const idxStr = detachBtn.getAttribute('data-bank-tx-idx');
                if (idxStr !== null) {
                    const idx = parseInt(idxStr, 10);
                    this.draft.attachedBankTransactions.splice(idx, 1);
                    this.renderBankTransactions();
                    this.notifyChange();
                }
                return;
            }
        });
    }

    private addNewRowWithAutoBalance(): void {
        if (this.isReadOnly()) return;
        let suggestedDebit = 0;
        let suggestedCredit = 0;

        const diff = this.draft.balanceDiff;
        if (diff > 0) {
            suggestedCredit = diff;
        } else if (diff < 0) {
            suggestedDebit = -diff;
        }

        const newMutation: AccountMutation = {
            id: crypto.randomUUID(),
            accountNumber: null,
            debit: suggestedDebit,
            credit: suggestedCredit
        };

        this.draft.mutations.push(newMutation);
        this.renderMutationRows();
        this.renderBankTransactions();
        this.notifyChange();
    }

    private renderMutationRows(): void {
        if (!this.tbody) return;

        this.destroyComboboxes();
        this.tbody.innerHTML = '';

        this.draft.mutations.forEach((mutation, index) => {
            const row = document.createElement('tr');
            row.className = 'mutation-row';
            row.dataset.mutationId = mutation.id;

            // 1. Account combobox selection cell
            const accountCell = document.createElement('td');
            const combobox = new AccountCombobox(
                accountCell,
                this.accounts,
                mutation.accountNumber,
                (accountNumber) => {
                    mutation.accountNumber = accountNumber;
                    this.renderBankTransactions();
                    this.notifyChange();
                }
            );
            this.comboboxes.push(combobox);
            row.appendChild(accountCell);

            // 2. Debit input cell
            const debitCell = document.createElement('td');
            const debitInput = document.createElement('input');
            debitInput.type = 'text';
            debitInput.className = 'form-input mutation-amount-input text-right';
            debitInput.dataset.writeAction = 'true';
            debitInput.placeholder = '0,00';
            debitInput.value = mutation.debit > 0 ? this.formatOren(mutation.debit) : '';

            debitInput.addEventListener('focus', () => {
                if (mutation.debit === 0 && mutation.credit === 0) {
                    const diff = this.draft.balanceDiff;
                    if (diff < 0) {
                        debitInput.value = this.formatOren(-diff);
                        mutation.debit = -diff;
                        this.renderBankTransactions();
                        this.notifyChange();
                    }
                }
            });

            debitInput.addEventListener('input', () => {
                const parsed = this.parseOren(debitInput.value);
                mutation.debit = parsed;
                if (parsed > 0) {
                    mutation.credit = 0;
                    creditInput.value = '';
                }
                this.renderBankTransactions();
                this.notifyChange();
            });
            debitCell.appendChild(debitInput);
            row.appendChild(debitCell);

            // 3. Credit input cell
            const creditCell = document.createElement('td');
            const creditInput = document.createElement('input');
            creditInput.type = 'text';
            creditInput.className = 'form-input mutation-amount-input text-right';
            creditInput.dataset.writeAction = 'true';
            creditInput.placeholder = '0,00';
            creditInput.value = mutation.credit > 0 ? this.formatOren(mutation.credit) : '';

            creditInput.addEventListener('focus', () => {
                if (mutation.credit === 0 && mutation.debit === 0) {
                    const diff = this.draft.balanceDiff;
                    if (diff > 0) {
                        creditInput.value = this.formatOren(diff);
                        mutation.credit = diff;
                        this.renderBankTransactions();
                        this.notifyChange();
                    }
                }
            });

            creditInput.addEventListener('input', () => {
                const parsed = this.parseOren(creditInput.value);
                mutation.credit = parsed;
                if (parsed > 0 && mutation.debit > 0) {
                    mutation.debit = 0;
                    debitInput.value = '';
                }
                this.renderBankTransactions();
                this.notifyChange();
            });
            creditCell.appendChild(creditInput);
            row.appendChild(creditCell);

            // 4. Action delete cell
            const actionCell = document.createElement('td');
            actionCell.className = 'text-center';
            const deleteBtn = document.createElement('button');
            deleteBtn.type = 'button';
            deleteBtn.className = 'btn-icon-danger';
            deleteBtn.dataset.writeAction = 'true';
            deleteBtn.innerHTML = '&times;';
            deleteBtn.title = I18n.t('DELETE_ROW');
            deleteBtn.disabled = this.draft.mutations.length <= 2;

            deleteBtn.addEventListener(HTTP_EVENT_CLICK, () => {
                if (this.draft.mutations.length <= 2) return;
                this.draft.mutations.splice(index, 1);
                this.renderMutationRows();
                this.renderBankTransactions();
                this.notifyChange();
            });
            actionCell.appendChild(deleteBtn);
            row.appendChild(actionCell);

            this.tbody!.appendChild(row);
        });
        applyReadOnlyControlState(this.tbody, this.isReadOnly());
    }

    private renderBankTransactions(): void {
        if (!this.options.showBankTransactions) return;
        if (!this.bankTxSectionEl || !this.bankTxGalleryEl || !this.bankTxActionsEl) return;

        const coupledAccounts = this.getCoupledBankAccounts();

        // If no mutations match any bank account, and no bank transactions attached, hide section
        if (coupledAccounts.length === 0 && this.draft.attachedBankTransactions.length === 0) {
            this.bankTxSectionEl.classList.add(CLASS_HIDDEN);
            return;
        }
        this.bankTxSectionEl.classList.remove(CLASS_HIDDEN);

        const totalCount = this.draft.attachedBankTransactions.length;
        if (this.bankTxCountEl) {
            this.bankTxCountEl.textContent = String(totalCount);
        }

        // Render attached bank transactions table
        if (totalCount === 0) {
            this.bankTxGalleryEl.innerHTML = `<p class="text-muted text-muted-sm">${I18n.t('NO_COUPLED_BANK_TRANSACTIONS') || 'Inga bankhändelser kopplade.'}</p>`;
        } else {
            const rowsHtml = this.draft.attachedBankTransactions.map((item, idx) => {
                const tx = item.transaction;
                const dateStr = tx.dateId ? dateStringFromDateNumber(tx.dateId) : (tx.valueDateId ? dateStringFromDateNumber(tx.valueDateId) : '-');
                const rawAmount = Number(tx.amount || 0);
                const amountFormatted = getCurrencyString(rawAmount);
                const amountClass = rawAmount >= 0 ? 'text-success font-semibold' : 'text-danger font-semibold';
                const signPrefix = rawAmount > 0 ? '+' : '';
                const accountDisplay = item.accountName || item.bankName || `Konto ${item.accountId}`;

                return `
                    <tr>
                        <td class="col-date"><span class="table-cell-date">${dateStr}</span></td>
                        <td class="col-account"><span class="text-secondary font-medium">${accountDisplay}</span></td>
                        <td class="col-description">
                            <div>${tx.text || '-'}</div>
                            ${tx.swishSender ? `<div class="text-muted text-xs">Swish: ${tx.swishSender}</div>` : ''}
                            ${tx.bankTransactionId ? `<div class="text-muted text-xs">Ref: ${tx.bankTransactionId}</div>` : ''}
                        </td>
                        <td class="col-amount text-right ${amountClass}">${signPrefix}${amountFormatted}</td>
                        <td class="col-actions">
                            <button type="button" class="attachment-delete-btn btn-detach-bank-tx" data-bank-tx-idx="${idx}" title="${I18n.t('DETACH_BANK_TRANSACTION') || 'Ta bort koppling'}" data-write-action>✕</button>
                        </td>
                    </tr>
                `;
            }).join('');

            const tableHtml = `
                <div class="table-responsive attached-bank-table-container">
                    <table class="table attached-bank-tx-table">
                        <thead>
                            <tr>
                                <th class="col-date">${I18n.t('DATE') || 'Datum'}</th>
                                <th class="col-account">${I18n.t('BANK_ACCOUNT') || 'Bankkonto'}</th>
                                <th class="col-description">${I18n.t('TRANSACTION_TEXT') || 'Beskrivning / Referens'}</th>
                                <th class="col-amount text-right">${I18n.t('AMOUNT') || 'Belopp'}</th>
                                <th class="col-actions"></th>
                            </tr>
                        </thead>
                        <tbody>
                            ${rowsHtml}
                        </tbody>
                    </table>
                </div>
            `;

            this.bankTxGalleryEl.innerHTML = tableHtml;
        }

        // Render single action button for coupling bank transactions
        if (coupledAccounts.length > 0) {
            this.bankTxActionsEl.innerHTML = `
                <button type="button" class="btn btn-secondary btn-sm btn-attach-bank-tx" data-write-action>
                    <span>💳</span> ${I18n.t('COUPLE_BANK_TRANSACTIONS') || 'Koppla bankhändelser'}
                </button>
            `;
        } else {
            this.bankTxActionsEl.innerHTML = '';
        }
        applyReadOnlyControlState(this.bankTxSectionEl, this.isReadOnly());
    }

    private getCoupledBankAccounts(): banking.IBankAccountProto[] {
        if (!this.bankAccounts || this.bankAccounts.length === 0) return [];
        const mutationAccounts = new Set(this.draft.mutations.map(m => m.accountNumber).filter(n => n != null));
        return this.bankAccounts.filter(acc => acc.accountingAccountNumber && mutationAccounts.has(acc.accountingAccountNumber));
    }

    private getNetMutationAmountForAccount(accountNumber: number): number {
        return this.draft.mutations
            .filter(m => m.accountNumber === accountNumber)
            .reduce((sum, m) => sum + (m.debit || 0) - (m.credit || 0), 0);
    }

    public hasChanges(): boolean {
        if (!this.initialDraft) return true;

        if (this.options.showDate && this.draft.date !== this.initialDraft.date) {
            return true;
        }

        if (this.options.showDescription && (this.draft.description || '').trim() !== (this.initialDraft.description || '').trim()) {
            return true;
        }

        const currentCols = this.draft.toColumnsMap();
        const initialCols = this.initialDraft.toColumnsMap();

        const currentKeys = Object.keys(currentCols);
        const initialKeys = Object.keys(initialCols);

        if (currentKeys.length !== initialKeys.length) {
            return true;
        }

        for (const k of currentKeys) {
            if (currentCols[Number(k)] !== initialCols[Number(k)]) {
                return true;
            }
        }

        if (this.draft.attachedBankTransactions.length !== this.initialDraft.attachedBankTransactions.length) {
            return true;
        }
        const initialBankTxIds = new Set(this.initialDraft.attachedBankTransactions.map(t => t.transaction.transactionId));
        if (this.draft.attachedBankTransactions.some(t => !initialBankTxIds.has(t.transaction.transactionId))) {
            return true;
        }

        return false;
    }

    private updateSummary(): void {
        const totalDebitKr = (this.draft.totalDebit / 100).toFixed(2).replace('.', ',');
        const totalCreditKr = (this.draft.totalCredit / 100).toFixed(2).replace('.', ',');

        if (this.totalDebitEl) {
            this.totalDebitEl.textContent = `${totalDebitKr} kr`;
        }

        if (this.totalCreditEl) {
            this.totalCreditEl.textContent = `${totalCreditKr} kr`;
        }

        const validation = this.validate();
        const isBalanced = this.draft.isBalanced;
        const requireChanges = this.options.requireChangesToSave ?? (this.options.mode === 'correction' || this.options.mode === 'initial_balance');
        const canSave = validation.valid && (!requireChanges || this.hasChanges());

        if (this.balanceBadgeEl) {
            if (isBalanced) {
                this.balanceBadgeEl.className = 'balance-badge balanced';
                this.balanceBadgeEl.innerHTML = `<span class="badge-icon">✓</span> <span class="badge-text">${I18n.t('BALANCED')}</span>`;
            } else {
                const diffKr = Math.abs(this.draft.balanceDiff / 100).toFixed(2).replace('.', ',');
                this.balanceBadgeEl.className = 'balance-badge unbalanced';
                this.balanceBadgeEl.innerHTML = `<span class="badge-icon">!</span> <span class="badge-text">${I18n.t('DIFF')}: ${diffKr} kr</span>`;
            }
        }

        if (this.saveButton) {
            const readOnly = this.isReadOnly();
            this.saveButton.disabled = readOnly || !canSave;
            if (readOnly) {
                this.saveButton.title = I18n.t('ERROR_SUBSCRIPTION_REQUIRED');
            } else {
                this.saveButton.removeAttribute('title');
            }
        }
    }

    private async handleSave(): Promise<void> {
        if (this.isReadOnly()) return;
        const validation = this.validate();
        if (!validation.valid) {
            this.showStatus(validation.error || I18n.t('ERROR_INVALID_TRANSACTION'), true);
            return;
        }

        if (this.options.beforeCommit) {
            const proceed = await this.options.beforeCommit(this.draft);
            if (!proceed) {
                return;
            }
        }

        if (this.saveButton) {
            this.saveButton.disabled = true;
            this.saveButton.textContent = I18n.t('SAVING');
        }

        try {
            this.clearStatus();
            if (this.options.onSave) {
                await this.options.onSave(this.draft);
            }
            if (this.saveButton) {
                this.saveButton.disabled = false;
                this.saveButton.textContent = I18n.t(this.options.saveButtonTextKey || 'BOOK_TRANSACTION');
            }
        } catch (error: any) {
            console.error("Failed to save transaction in editor:", error);
            this.showStatus(error?.message || I18n.t('ERROR_SAVE_FAILED'), true);
            if (this.saveButton) {
                this.saveButton.disabled = false;
                this.saveButton.textContent = I18n.t(this.options.saveButtonTextKey || 'BOOK_TRANSACTION');
            }
        }
    }


    showStatus(message: string, isError: boolean): void {
        if (!this.statusMessageEl) return;
        this.statusMessageEl.textContent = message;
        this.statusMessageEl.className = `tx-status-message ${isError ? 'error' : 'success'}`;
        this.statusMessageEl.style.display = 'block';
    }

    clearStatus(): void {
        if (!this.statusMessageEl) return;
        this.statusMessageEl.textContent = '';
        this.statusMessageEl.style.display = 'none';
    }

    private notifyChange(): void {
        this.renderBankTransactions();
        this.updateSummary();
        if (this.options.onChange) {
            this.options.onChange();
        }
    }

    private formatOren(oren: number): string {
        if (!oren || isNaN(oren)) return '';
        const kronor = (oren / 100).toFixed(2);
        return kronor.replace('.', ',');
    }

    private parseOren(valStr: string): number {
        if (!valStr) return 0;
        const normalized = valStr.replace(/\s/g, '').replace(',', '.');
        const num = parseFloat(normalized);
        if (isNaN(num) || num <= 0) return 0;
        return Math.round(num * 100);
    }
}
