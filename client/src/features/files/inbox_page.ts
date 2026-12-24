import { PanelHandler, PageManager } from "@tingdahl/tsutils/ui";
import { I18n } from "../../core/i18n.js";
import { FilesManager } from "./files_manager.js";
import { BankingManager } from "../banking/banking_manager.js";
import { showMatchAccountingTransactionsModal } from "../banking/match_accounting_transactions_modal.js";
import { CompanyManager } from "../company/company_manager.js";
import { BankStatementInterpreter, matchBankAccount, ParsedBankStatement } from "../banking/bank_statement_interpreter.js";
import { thumbnailToDataUrl, generateMicroThumbnail } from "./thumbnail_utils.js";
import { getCapabilities } from "../../core/capabilities.js";
import { appExtension } from "@app-extension";
import { showConfirmationDialog, dateStringFromDateNumber, getCurrencyString, escapeHtml } from "../../core/utils.js";
import { AddTransactionPage } from "../accounting/add_transaction/add_transaction_page.js";
import { files, companies } from "../../proto/compiled_proto.js";
import {
    HTTP_EVENT_CLICK,
    CLASS_HIDDEN,
    CLASS_DRAGOVER,
    CLASS_SELECTED,
    HEADER_AUTHORIZATION,
    getCompanyApiPath,
    getAuthBearerString,
} from "../../core/common.js";
import { isReadOnlyMode, applyReadOnlyControlState } from "../../core/read_only.js";

const SKATTEKONTO_ACCOUNT_NUMBER = 1630;

/**
 * Inbox Page with Two Subsections:
 * 1. Files & Receipts (unassigned inbox files)
 * 2. Unassociated Bank Transactions (bank events not linked to GL transactions)
 */
export class InboxPage extends PanelHandler {
    private filesManager: FilesManager;
    private bankingManager: BankingManager;
    private companyManager: CompanyManager;
    private pageManager: PageManager;
    private bankStatementInterpreter: BankStatementInterpreter;
    private panelElement: HTMLElement | null = null;
    private selectedBankTxKeys: Set<string> = new Set();
    private attemptedThumbnailBackfillIds: Set<number> = new Set();
    private backfillCompanyId: string | null = null;
    private pendingSkattekontoRestore: (() => void) | null = null;

    constructor(
        filesManager: FilesManager,
        bankingManager: BankingManager,
        companyManager: CompanyManager,
        pageManager: PageManager
    ) {
        super('inbox-panel');
        this.filesManager = filesManager;
        this.bankingManager = bankingManager;
        this.companyManager = companyManager;
        this.pageManager = pageManager;
        this.bankStatementInterpreter = new BankStatementInterpreter();
    }

    async init(): Promise<void> {
        await super.init();
        this.panelElement = document.getElementById(this.id);
    }

    private isReadOnly(): boolean {
        const companyId = this.companyManager.getCompanyDetails?.()?.id;
        return isReadOnlyMode(companyId != null ? String(companyId) : undefined);
    }

    private applyReadOnlyState(): void {
        if (this.panelElement) {
            applyReadOnlyControlState(this.panelElement, this.isReadOnly());
        }
    }

    private getInboxEmailAddress(): string | null {
        const domain = getCapabilities().incoming_email_domain?.trim();
        const companyId = this.companyManager.getCompanyDetails?.()?.id;
        if (!domain || !companyId) {
            return null;
        }
        return `${String(companyId)}@${domain}`;
    }

    async refresh(): Promise<void> {
        if (!this.panelElement) return;

        this.pendingSkattekontoRestore?.();
        this.selectedBankTxKeys.clear();
        const currentCompId = this.companyManager.getCompanyDetails?.()?.id;
        const currentCompIdStr = currentCompId != null ? String(currentCompId) : null;
        if (currentCompIdStr !== this.backfillCompanyId) {
            this.attemptedThumbnailBackfillIds.clear();
            this.backfillCompanyId = currentCompIdStr;
        }

        const inboxEmailAddress = this.getInboxEmailAddress();
        const emailBannerHtml = inboxEmailAddress ? `
                <div class="inbox-email-banner write-only-action" id="inbox-email-banner">
                    <span class="inbox-email-icon" aria-hidden="true">✉️</span>
                    <div class="inbox-email-banner-info">
                        <div class="inbox-email-banner-label">${I18n.t('INBOX_EMAIL_LABEL')}</div>
                        <code class="inbox-email-address" id="inbox-email-address">${escapeHtml(inboxEmailAddress)}</code>
                        <p class="inbox-email-hint">${I18n.t('INBOX_EMAIL_HINT')}</p>
                    </div>
                    <button type="button" class="btn btn-secondary inbox-email-copy-btn" id="btn-copy-inbox-email">
                        ${I18n.t('INBOX_EMAIL_COPY')}
                    </button>
                </div>
        ` : '';

        const caps = getCapabilities();
        const isDesktopLocal = caps.mode === 'local';
        const company = typeof this.companyManager?.getCompanyDetails === 'function'
            ? this.companyManager.getCompanyDetails()
            : null;
        const isCorporation =
            company?.companyType === companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_INCORPORATED;
        const showSkattekontoButton = !isDesktopLocal && isCorporation;

        const callbackState = this.consumeSkattekontoCallbackParams();
        const forceRefreshBank = callbackState?.status === 'ok';

        this.panelElement.innerHTML = `
            <div class="panel-header-row">
                <div>
                    <h1 data-i18n="INBOX">${I18n.t('INBOX')}</h1>
                    <p class="panel-subtitle" data-i18n="INBOX_SUBTITLE">${I18n.t('INBOX_SUBTITLE')}</p>
                </div>
            </div>

            <!-- Subsection 1: Files and receipts -->
            <div class="inbox-section">
                <div class="inbox-section-header">
                    <div>
                        <h2>${I18n.t('INBOX_FILES_SECTION')}</h2>
                        <p class="panel-subtitle">${I18n.t('INBOX_FILES_SECTION_SUBTITLE')}</p>
                    </div>
                </div>

                ${emailBannerHtml}

                <div class="inbox-dropzone" id="inbox-dropzone" data-write-action>
                    <span class="inbox-dropzone-icon">📥</span>
                    <div class="inbox-dropzone-text">
                        <strong>${I18n.t('UPLOAD_TO_INBOX')}</strong>
                        <p>${I18n.t('DROP_FILES_HERE')}</p>
                    </div>
                    <input type="file" id="inbox-file-input" class="inbox-file-input hidden" multiple accept="image/*,application/pdf" data-write-action />
                </div>

                <div id="inbox-gallery-container" class="inbox-gallery-container">
                    <div class="inbox-loading-state">
                        <div class="spinner"></div>
                        <p>${I18n.t('INITIALIZING')}</p>
                    </div>
                </div>
            </div>

            <!-- Subsection 2: Unassociated bank transactions -->
            <div class="inbox-section">
                <div class="inbox-section-header flex-between">
                    <div>
                        <h2>${I18n.t('INBOX_BANK_SECTION')}</h2>
                        <p class="panel-subtitle">${I18n.t('INBOX_BANK_SECTION_SUBTITLE')}</p>
                    </div>
                    <div class="inbox-bank-actions">
                        <button type="button" class="btn btn-primary hidden" id="btn-book-selected-tx" data-write-action>
                            <span>📝</span> ${I18n.t('BOOK_SELECTED_TRANSACTIONS')}
                        </button>
                        <button type="button" class="btn btn-danger hidden" id="btn-delete-selected-tx" data-write-action>
                            <span>🗑️</span> ${I18n.t('DELETE_SELECTED')}
                        </button>
                        <button type="button" class="btn btn-primary" id="btn-read-bank-statement" data-write-action>
                            <span>📄</span> ${I18n.t('READ_BANK_STATEMENT')}
                        </button>
                        ${showSkattekontoButton ? `
                        <button type="button" class="btn btn-secondary" id="btn-read-skattekonto" data-write-action disabled>
                            <span>🏛️</span> ${I18n.t('READ_SKATTEKONTO')}
                        </button>` : ''}
                        <input type="file" id="inbox-bank-statement-input" class="hidden" accept=".csv,.txt,.xml,.camt,.ofx,.xlsx,*/*" data-write-action />
                    </div>

                </div>

                <div id="inbox-skattekonto-banner" class="skattekonto-banner hidden" role="status"></div>

                <div id="inbox-bank-container" class="inbox-bank-container">
                    <div class="inbox-loading-state">
                        <div class="spinner"></div>
                        <p>${I18n.t('INITIALIZING')}</p>
                    </div>
                </div>
            </div>

            <!-- Modal container for selecting bank account if multiple exist -->
            <div id="inbox-account-select-modal" class="modal-overlay hidden">
                <div class="modal-container modal-md">
                    <div class="modal-header">
                        <h2 id="inbox-account-modal-title">${I18n.t('SELECT_TARGET_BANK_ACCOUNT')}</h2>
                        <button type="button" class="btn-close" id="btn-close-account-modal">&times;</button>
                    </div>
                    <div class="modal-body">
                        <div class="form-group">
                            <label class="form-label">${I18n.t('BANK_ACCOUNTS')}</label>
                            <select id="inbox-target-account-select" class="form-select"></select>
                        </div>
                    </div>
                    <div class="modal-footer">
                        <button type="button" class="btn btn-secondary" id="btn-cancel-account-modal">${I18n.t('CANCEL')}</button>
                        <button type="button" class="btn btn-primary" id="btn-confirm-account-modal">${I18n.t('CONTINUE') || 'Fortsätt'}</button>
                    </div>
                </div>
            </div>
        `;

        this.bindEmailCopyAction(inboxEmailAddress);
        this.bindDropzone();
        this.bindBankStatementActions();
        this.renderSkattekontoBanner(callbackState);
        if (showSkattekontoButton) {
            this.bindSkattekontoAction();
        }

        await Promise.all([
            this.loadGallery(true),
            this.loadBankTransactions(forceRefreshBank),
            showSkattekontoButton ? this.updateSkattekontoButtonState(company) : Promise.resolve(),
        ]);
        this.applyReadOnlyState();
    }

    private bindEmailCopyAction(emailAddress: string | null): void {
        if (!emailAddress) return;
        const copyBtn = this.panelElement?.querySelector('#btn-copy-inbox-email') as HTMLButtonElement | null;
        if (!copyBtn) return;

        copyBtn.addEventListener(HTTP_EVENT_CLICK, () => {
            const markCopied = () => {
                const originalText = I18n.t('INBOX_EMAIL_COPY');
                copyBtn.textContent = I18n.t('INBOX_EMAIL_COPIED');
                setTimeout(() => {
                    copyBtn.textContent = originalText;
                }, 2000);
            };
            if (navigator.clipboard?.writeText) {
                navigator.clipboard.writeText(emailAddress).then(markCopied).catch(() => {
                    // Clipboard write denied; address remains selectable in DOM
                });
            }
        });
    }

    private consumeSkattekontoCallbackParams(): { status: string; imported: string; skipped: string; error: string } | null {
        const params = new URLSearchParams(window.location.search);
        const status = params.get('skattekonto_status');
        if (!status) {
            return null;
        }
        const result = {
            status,
            imported: params.get('skattekonto_imported') || '0',
            skipped: params.get('skattekonto_skipped') || '0',
            error: params.get('skattekonto_error') || '',
        };
        params.delete('skattekonto_status');
        params.delete('skattekonto_imported');
        params.delete('skattekonto_skipped');
        params.delete('skattekonto_error');
        const cleanSearch = params.toString();
        window.history.replaceState({}, '', `${window.location.pathname}${cleanSearch ? `?${cleanSearch}` : ''}`);
        return result;
    }

    private renderSkattekontoBanner(state: { status: string; imported: string; skipped: string; error: string } | null): void {
        const banner = this.panelElement?.querySelector('#inbox-skattekonto-banner') as HTMLElement | null;
        if (!banner || !state) return;

        let message = '';
        let variantClass = 'skattekonto-banner-error';

        if (state.status === 'ok') {
            variantClass = 'skattekonto-banner-success';
            message = I18n.t('SKATTEKONTO_IMPORT_SUCCESS')
                .replace('{imported}', state.imported)
                .replace('{skipped}', state.skipped);
        } else if (state.status === 'cancelled') {
            variantClass = 'skattekonto-banner-warning';
            message = I18n.t('SKATTEKONTO_IMPORT_CANCELLED');
        } else {
            switch (state.error) {
                case 'unauthorized':
                    message = I18n.t('SKATTEKONTO_ERROR_UNAUTHORIZED');
                    break;
                case 'not_found':
                    message = I18n.t('SKATTEKONTO_ERROR_NOT_FOUND');
                    break;
                case 'closed':
                    message = I18n.t('SKATTEKONTO_ERROR_CLOSED');
                    break;
                case 'invalid_org_nr':
                    message = I18n.t('SKATTEKONTO_ERROR_INVALID_ORG_NR');
                    break;
                case 'missing_1630':
                    message = I18n.t('SKATTEKONTO_DISABLED_NO_1630');
                    break;
                default:
                    message = I18n.t('SKATTEKONTO_IMPORT_ERROR');
                    break;
            }
        }

        banner.className = `skattekonto-banner ${variantClass}`;
        banner.innerHTML = escapeHtml(message);
    }

    private async updateSkattekontoButtonState(company: companies.ICompanyProtoRow | null): Promise<void> {
        const btn = this.panelElement?.querySelector('#btn-read-skattekonto') as HTMLButtonElement | null;
        if (!btn) return;

        const caps = getCapabilities();
        if (!caps.skattekonto_enabled) {
            btn.disabled = true;
            btn.title = I18n.t('SKATTEKONTO_DISABLED_NO_CREDENTIALS');
            return;
        }
        if (!company?.legalId?.trim()) {
            btn.disabled = true;
            btn.title = I18n.t('SKATTEKONTO_DISABLED_NO_ORG_NR');
            return;
        }

        let has1630 = false;
        try {
            const accountingMgr = typeof this.companyManager?.getAccountingManager === 'function'
                ? this.companyManager.getAccountingManager()
                : null;
            if (accountingMgr) {
                const accounts = await accountingMgr.getAccounts();
                has1630 = Array.isArray(accounts) && accounts.some(
                    acc => acc.number === SKATTEKONTO_ACCOUNT_NUMBER && !acc.disabled
                );
            }
        } catch (err) {
            console.warn('Failed to verify BAS 1630 account for Skattekonto:', err);
        }

        if (!has1630) {
            btn.disabled = true;
            btn.title = I18n.t('SKATTEKONTO_DISABLED_NO_1630');
            return;
        }

        btn.disabled = false;
        btn.title = '';
    }

    private bindSkattekontoAction(): void {
        const btn = this.panelElement?.querySelector('#btn-read-skattekonto') as HTMLButtonElement | null;
        if (!btn) return;

        btn.addEventListener(HTTP_EVENT_CLICK, async () => {
            if (this.isReadOnly() || btn.disabled) return;
            const companyId = typeof this.companyManager?.getCompanyId === 'function'
                ? this.companyManager.getCompanyId()
                : null;
            if (!companyId) return;

            const originalHtml = btn.innerHTML;
            let restored = false;
            const restoreButton = () => {
                if (restored) return;
                restored = true;
                window.removeEventListener('pageshow', onPageShow);
                if (this.pendingSkattekontoRestore === restoreButton) {
                    this.pendingSkattekontoRestore = null;
                }
                if (btn.isConnected) {
                    btn.innerHTML = originalHtml;
                    btn.disabled = this.isReadOnly();
                }
            };
            const onPageShow = () => {
                restoreButton();
            };
            this.pendingSkattekontoRestore?.();
            this.pendingSkattekontoRestore = restoreButton;
            window.addEventListener('pageshow', onPageShow);

            btn.disabled = true;
            btn.innerHTML = `<span>⏳</span> ${escapeHtml(I18n.t('SKATTEKONTO_CONNECTING'))}`;

            try {
                const token = typeof this.companyManager?.getToken === 'function'
                    ? await this.companyManager.getToken()
                    : null;
                const headers: Record<string, string> = {};
                if (token) {
                    headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
                }
                const resp = await fetch(getCompanyApiPath(companyId, 'skattekonto/authorize'), {
                    method: 'POST',
                    headers,
                });
                if (!resp.ok) {
                    throw new Error(I18n.t('SKATTEKONTO_IMPORT_ERROR'));
                }
                const data = await resp.json();
                if (!data?.authorize_url) {
                    throw new Error(I18n.t('SKATTEKONTO_IMPORT_ERROR'));
                }
                window.location.assign(data.authorize_url);
            } catch (err: any) {
                console.error('Failed to initiate Skattekonto authorization:', err);
                alert(err?.message || I18n.t('SKATTEKONTO_IMPORT_ERROR'));
                restoreButton();
            }
        });
    }

    private bindDropzone(): void {
        const dropzone = this.panelElement?.querySelector('#inbox-dropzone');
        const fileInput = this.panelElement?.querySelector('#inbox-file-input') as HTMLInputElement | null;

        if (!dropzone || !fileInput) return;

        const handleFiles = async (filesList: FileList | File[] | null) => {
            if (this.isReadOnly()) return;
            const filesToUpload = filesList ? Array.from(filesList) : [];
            if (filesToUpload.length === 0) return;

            const textEl = dropzone.querySelector('.inbox-dropzone-text strong');
            if (textEl) textEl.textContent = `⏳ ${I18n.t('UPLOAD_IN_PROGRESS')}`;

            for (const file of filesToUpload) {
                try {
                    await this.filesManager.uploadFile(file, {
                        type: files.ReferenceType.UNASSIGNED,
                        id: 0
                    });
                } catch (err: any) {
                    console.error("Failed to upload to inbox:", err);
                    alert(err?.message || I18n.t('ERROR_UPLOAD_FAILED'));
                }
            }

            await this.loadGallery(true);
            if (textEl) textEl.textContent = I18n.t('UPLOAD_TO_INBOX');
        };

        dropzone.addEventListener(HTTP_EVENT_CLICK, () => {
            if (this.isReadOnly()) return;
            fileInput.click();
        });

        fileInput.addEventListener('change', () => {
            const selected = fileInput.files ? Array.from(fileInput.files) : [];
            fileInput.value = '';
            handleFiles(selected);
        });

        dropzone.addEventListener('dragover', (e) => {
            e.preventDefault();
            e.stopPropagation();
            if (this.isReadOnly()) return;
            dropzone.classList.add(CLASS_DRAGOVER);
        });

        dropzone.addEventListener('dragleave', (e) => {
            e.preventDefault();
            e.stopPropagation();
            dropzone.classList.remove(CLASS_DRAGOVER);
        });

        dropzone.addEventListener('drop', (e) => {
            e.preventDefault();
            e.stopPropagation();
            dropzone.classList.remove(CLASS_DRAGOVER);
            if (this.isReadOnly()) return;
            const dragEvent = e as DragEvent;
            if (dragEvent.dataTransfer?.files) {
                handleFiles(dragEvent.dataTransfer.files);
            }
        });
    }

    private bindBankStatementActions(): void {
        const readBtn = this.panelElement?.querySelector('#btn-read-bank-statement') as HTMLButtonElement | null;
        const deleteSelectedBtn = this.panelElement?.querySelector('#btn-delete-selected-tx') as HTMLButtonElement | null;
        const bookSelectedBtn = this.panelElement?.querySelector('#btn-book-selected-tx') as HTMLButtonElement | null;
        const fileInput = this.panelElement?.querySelector('#inbox-bank-statement-input') as HTMLInputElement | null;
        const modal = this.panelElement?.querySelector('#inbox-account-select-modal') as HTMLElement | null;
        const accountSelect = this.panelElement?.querySelector('#inbox-target-account-select') as HTMLSelectElement | null;
        const btnCloseModal = this.panelElement?.querySelector('#btn-close-account-modal') as HTMLButtonElement | null;
        const btnCancelModal = this.panelElement?.querySelector('#btn-cancel-account-modal') as HTMLButtonElement | null;
        const btnConfirmModal = this.panelElement?.querySelector('#btn-confirm-account-modal') as HTMLButtonElement | null;

        if (!readBtn || !fileInput) return;

        let pendingStatement: ParsedBankStatement | null = null;

        const hideModal = () => {
            if (modal) modal.classList.add(CLASS_HIDDEN);
            pendingStatement = null;
        };

        if (btnCloseModal) btnCloseModal.onclick = hideModal;
        if (btnCancelModal) btnCancelModal.onclick = hideModal;

        if (btnConfirmModal) {
            btnConfirmModal.onclick = async () => {
                if (accountSelect && accountSelect.value && pendingStatement && pendingStatement.transactions.length > 0) {
                    const targetAccountId = Number(accountSelect.value);
                    hideModal();

                    const originalBtnText = readBtn.innerHTML;
                    readBtn.disabled = true;
                    readBtn.innerHTML = `<span>⏳</span> ${I18n.t('IMPORTING_STATEMENT')}`;

                    try {
                        await this.bankingManager.addTransactions(targetAccountId, pendingStatement.transactions);
                        await this.loadBankTransactions();
                    } catch (err: any) {
                        console.error("Failed to upload bank statement:", err);
                        alert(err?.message || I18n.t('ERROR_SAVE_FAILED'));
                    } finally {
                        readBtn.disabled = false;
                        readBtn.innerHTML = originalBtnText;
                    }
                }
            };
        }

        if (bookSelectedBtn) {
            bookSelectedBtn.addEventListener(HTTP_EVENT_CLICK, async () => {
                if (this.isReadOnly()) return;
                const unassociated = await this.bankingManager.getUnassociatedTransactions();
                const selectedItems = unassociated.filter(u => this.selectedBankTxKeys.has(`${u.accountId}:${u.transaction.transactionId}`));
                if (selectedItems.length > 0) {
                    AddTransactionPage.openWithContext(this.pageManager, {
                        bankTransactions: selectedItems
                    }, 'purchase');
                }
            });
        }

        if (deleteSelectedBtn) {
            deleteSelectedBtn.addEventListener(HTTP_EVENT_CLICK, async () => {
                if (this.isReadOnly()) return;
                const count = this.selectedBankTxKeys.size;
                if (count === 0) return;

                const confirmMsg = I18n.t('CONFIRM_DELETE_SELECTED_TRANSACTIONS').replace('{count}', String(count));
                const confirmed = await showConfirmationDialog({
                    title: I18n.t('DELETE'),
                    message: confirmMsg,
                    confirmText: I18n.t('DELETE'),
                    cancelText: I18n.t('CANCEL'),
                });

                if (!confirmed) return;

                const originalBtnHtml = deleteSelectedBtn.innerHTML;
                deleteSelectedBtn.disabled = true;
                deleteSelectedBtn.innerHTML = `<span>⏳</span> ${I18n.t('INITIALIZING')}`;

                try {
                    const keysToDelete = Array.from(this.selectedBankTxKeys);
                    for (const key of keysToDelete) {
                        const [accIdStr, txIdStr] = key.split(':');
                        const accountId = Number(accIdStr);
                        const txId = Number(txIdStr);
                        if (!isNaN(accountId) && !isNaN(txId)) {
                            await this.bankingManager.deleteBankTransaction(accountId, txId);
                        }
                    }
                    this.selectedBankTxKeys.clear();
                    await this.loadBankTransactions();
                } catch (err: any) {
                    console.error("Failed to delete selected bank transactions:", err);
                    alert(err?.message || I18n.t('ERROR_DELETE_FAILED'));
                } finally {
                    deleteSelectedBtn.disabled = false;
                    deleteSelectedBtn.innerHTML = originalBtnHtml;
                }
            });
        }


        readBtn.addEventListener(HTTP_EVENT_CLICK, async () => {
            if (this.isReadOnly()) return;
            try {
                const accounts = await this.bankingManager.getAccounts();
                if (!accounts || accounts.length === 0) {
                    alert(I18n.t('NO_BANK_ACCOUNTS_FOR_IMPORT'));
                    return;
                }
                fileInput.click();
            } catch (err: any) {
                console.error("Failed to load accounts for statement upload:", err);
                alert(err?.message || I18n.t('FAILED_TO_CONNECT'));
            }
        });

        fileInput.addEventListener('change', async () => {
            if (this.isReadOnly()) {
                fileInput.value = '';
                return;
            }
            const filesList = fileInput.files;
            if (!filesList || filesList.length === 0) {
                return;
            }

            const file = filesList[0];
            fileInput.value = '';

            const originalBtnText = readBtn.innerHTML;
            readBtn.disabled = true;
            readBtn.innerHTML = `<span>⏳</span> ${I18n.t('IMPORTING_STATEMENT')}`;

            try {
                const parsed = await this.bankStatementInterpreter.parse(file);
                if (!parsed.transactions || parsed.transactions.length === 0) {
                    alert(I18n.t('NO_UNASSOCIATED_TRANSACTIONS'));
                    return;
                }

                const accounts = await this.bankingManager.getAccounts();
                const matched = matchBankAccount(parsed, accounts);

                if (matched && matched.accountId != null) {
                    // Exact match found! Upload directly
                    await this.bankingManager.addTransactions(matched.accountId, parsed.transactions);
                    await this.loadBankTransactions();
                } else {
                    // Prompt user to select target account
                    pendingStatement = parsed;
                    if (accountSelect && modal) {
                        accountSelect.innerHTML = accounts.map(acc => {
                            const name = acc.accountName || acc.bankName || `Konto ${acc.accountId}`;
                            const accNum = acc.accountNumber || acc.iban || '';
                            return `<option value="${acc.accountId}">${name} ${accNum ? `(${accNum})` : ''}</option>`;
                        }).join('');
                        modal.classList.remove(CLASS_HIDDEN);
                    }
                }
            } catch (err: any) {
                console.error("Failed to parse and upload bank statement:", err);
                alert(err?.message || I18n.t('ERROR_SAVE_FAILED'));
            } finally {
                readBtn.disabled = false;
                readBtn.innerHTML = originalBtnText;
            }
        });
    }

    private updateSelectedBankTxUI(): void {
        const deleteSelectedBtn = this.panelElement?.querySelector('#btn-delete-selected-tx') as HTMLButtonElement | null;
        const bookSelectedBtn = this.panelElement?.querySelector('#btn-book-selected-tx') as HTMLButtonElement | null;
        const selectAllCheckbox = this.panelElement?.querySelector('#inbox-select-all-tx') as HTMLInputElement | null;
        const rowCheckboxes = this.panelElement?.querySelectorAll('.inbox-tx-checkbox') as NodeListOf<HTMLInputElement> | null;

        const totalRows = rowCheckboxes ? rowCheckboxes.length : 0;
        const selectedCount = this.selectedBankTxKeys.size;

        if (bookSelectedBtn) {
            if (selectedCount > 0) {
                bookSelectedBtn.classList.remove(CLASS_HIDDEN);
                bookSelectedBtn.innerHTML = `<span>📝</span> ${I18n.t('BOOK_SELECTED_TRANSACTIONS')} (${selectedCount})`;
            } else {
                bookSelectedBtn.classList.add(CLASS_HIDDEN);
            }
        }

        if (deleteSelectedBtn) {
            if (selectedCount > 0) {
                deleteSelectedBtn.classList.remove(CLASS_HIDDEN);
                deleteSelectedBtn.innerHTML = `<span>🗑️</span> ${I18n.t('DELETE_SELECTED')} (${selectedCount})`;
            } else {
                deleteSelectedBtn.classList.add(CLASS_HIDDEN);
            }
        }

        if (selectAllCheckbox && totalRows > 0) {
            selectAllCheckbox.checked = selectedCount === totalRows;
            selectAllCheckbox.indeterminate = selectedCount > 0 && selectedCount < totalRows;
        }
    }

    private async loadGallery(forceRefresh: boolean = false): Promise<void> {
        const container = this.panelElement?.querySelector('#inbox-gallery-container');
        if (!container) return;

        try {
            const filesList = await this.filesManager.getUnassignedFiles(forceRefresh);

            if (!filesList || filesList.length === 0) {
                container.innerHTML = `
                    <div class="inbox-empty-state">
                        <span class="inbox-empty-icon">📁</span>
                        <h3>${I18n.t('NO_FILES_IN_INBOX')}</h3>
                        <p>${I18n.t('NO_FILES_IN_INBOX_DESC')}</p>
                    </div>
                `;
                return;
            }

            const cardsHtml = filesList.map(file => {
                const thumbDataUrl = file.thumbnail ? thumbnailToDataUrl(file.thumbnail) : '';
                const isPdf = file.name?.toLowerCase().endsWith('.pdf');
                const createdDate = file.createdAtUnixMs ? new Date(Number(file.createdAtUnixMs)).toLocaleDateString() : '';
                const safeFileName = escapeHtml(file.name || '');
                const displayFileName = safeFileName || String(file.fileId);

                return `
                    <div class="unassigned-card" data-file-id="${file.fileId}">
                        <div class="unassigned-card-thumb">
                            ${thumbDataUrl ? `<img src="${thumbDataUrl}" alt="${safeFileName || 'Dokument'}">` : `<span class="unassigned-card-fallback-icon">${isPdf ? '📄' : '🖼️'}</span>`}
                            <button type="button" class="unassigned-card-view-btn inbox-view-btn" title="${I18n.t('PREVIEW')}">
                                🔍
                            </button>
                        </div>
                        <div class="unassigned-card-info">
                            <div class="unassigned-card-name" title="${safeFileName || file.fileId}">
                                ${displayFileName}
                            </div>
                            <div class="unassigned-card-meta">
                                <span>${createdDate}</span>
                                <div class="unassigned-card-actions">
                                    <button type="button" class="btn btn-primary btn-xs inbox-book-btn" title="${I18n.t('BOOK_TRANSACTION_ACTION')}" data-write-action>
                                        <span>📝</span> ${I18n.t('BOOK_TRANSACTION_ACTION')}
                                    </button>
                                    <button type="button" class="btn-icon-danger inbox-delete-btn" title="${I18n.t('DELETE')}" data-write-action>
                                        🗑️
                                    </button>
                                </div>
                            </div>
                        </div>
                    </div>
                `;
            }).join('');

            container.innerHTML = `
                <div class="inbox-grid">
                    ${cardsHtml}
                </div>
            `;

            // Bind card event listeners
            const cards = container.querySelectorAll('.unassigned-card');
            cards.forEach(card => {
                const fileId = card.getAttribute('data-file-id');
                if (!fileId) return;

                const viewBtn = card.querySelector('.inbox-view-btn') as HTMLButtonElement | null;
                const thumbEl = card.querySelector('.unassigned-card-thumb') as HTMLElement | null;
                const deleteBtn = card.querySelector('.inbox-delete-btn') as HTMLButtonElement | null;
                const bookBtn = card.querySelector('.inbox-book-btn') as HTMLButtonElement | null;

                if (bookBtn) {
                    bookBtn.onclick = (e) => {
                        e.stopPropagation();
                        if (this.isReadOnly()) return;
                        const selected = filesList.find(f => String(f.fileId) === String(fileId));
                        if (selected) {
                            AddTransactionPage.openWithContext(this.pageManager, {
                                attachedFiles: [selected]
                            }, 'purchase');
                        }
                    };
                }

                const openViewer = (e: Event) => {
                    e.stopPropagation();
                    try {
                        const url = this.filesManager.getViewFileUrl(fileId);
                        window.open(url, '_blank');
                    } catch (err: any) {
                        console.error("Failed to open file:", err);
                        alert(err?.message || I18n.t('ERROR_FILE_NOT_FOUND'));
                    }
                };

                if (viewBtn) viewBtn.onclick = openViewer;
                if (thumbEl) thumbEl.onclick = openViewer;

                if (deleteBtn) {
                    deleteBtn.onclick = async (e) => {
                        e.stopPropagation();
                        if (this.isReadOnly()) return;
                        const confirmed = await showConfirmationDialog({
                            title: I18n.t('CONFIRM_DELETE_FILE'),
                            message: I18n.t('CONFIRM_DELETE_FILE'),
                            confirmText: I18n.t('DELETE'),
                            cancelText: I18n.t('CANCEL')
                        });
                        if (!confirmed) return;

                        try {
                            await this.filesManager.deleteFile(fileId);
                            await this.loadGallery();
                        } catch (err: any) {
                            console.error("Failed to delete inbox file:", err);
                            alert(err?.message || I18n.t('ERROR_DELETE_FAILED'));
                        }
                    };
                }
            });

            void this.backfillMissingThumbnails(filesList);
            this.applyReadOnlyState();
        } catch (err: any) {
            console.error("Failed to load inbox gallery:", err);
            container.innerHTML = `
                <div class="inbox-error-message">
                    <p class="text-danger">${escapeHtml(err?.message) || I18n.t('FAILED_TO_LOAD_COMPANIES')}</p>
                </div>
            `;
        }
    }

    private async backfillMissingThumbnails(filesList: files.IFileMetadataProto[]): Promise<void> {
        const companyId = this.companyManager.getCompanyDetails?.()?.id;
        const companyIdStr = companyId != null ? String(companyId) : null;
        if (!companyIdStr) return;

        if (this.isReadOnly()) {
            return;
        }

        const missing = filesList.filter(
            (f) => f.fileId != null &&
                (!f.thumbnail || f.thumbnail.length === 0) &&
                !this.attemptedThumbnailBackfillIds.has(Number(f.fileId))
        );
        if (missing.length === 0) return;

        for (const file of missing) {
            const fileId = Number(file.fileId);
            if (!Number.isFinite(fileId)) continue;

            // Abort if the user switched companies while backfilling
            const activeCompId = this.companyManager.getCompanyDetails?.()?.id;
            if (activeCompId == null || String(activeCompId) !== companyIdStr) {
                return;
            }

            this.attemptedThumbnailBackfillIds.add(fileId);

            try {
                const downloadUrl = await this.filesManager.getDownloadUrl(fileId);
                const resp = await fetch(downloadUrl);
                if (!resp.ok) continue;

                const blob = await resp.blob();
                const fileObj = new File([blob], file.name || 'file', { type: blob.type });
                const thumb = await generateMicroThumbnail(fileObj);
                if (!thumb || thumb.length === 0) continue;

                await this.filesManager.updateFileThumbnail(fileId, thumb);

                const dataUrl = thumbnailToDataUrl(thumb);
                if (!dataUrl) continue;

                const cardThumb = this.panelElement?.querySelector(
                    `.unassigned-card[data-file-id="${fileId}"] .unassigned-card-thumb`
                );
                if (cardThumb) {
                    const fallback = cardThumb.querySelector('.unassigned-card-fallback-icon');
                    const existingImg = cardThumb.querySelector('img');
                    if (existingImg) {
                        existingImg.src = dataUrl;
                    } else if (fallback) {
                        const img = document.createElement('img');
                        img.src = dataUrl;
                        img.alt = file.name || 'Dokument';
                        fallback.replaceWith(img);
                    }
                }
            } catch (err) {
                console.warn(`Failed to backfill thumbnail for file ${fileId}:`, err);
            }
        }
    }

    private async loadBankTransactions(forceRefresh: boolean = false): Promise<void> {
        const container = this.panelElement?.querySelector('#inbox-bank-container');
        if (!container) return;

        try {
            const unassociated = forceRefresh
                ? await this.bankingManager.getUnassociatedTransactions(true)
                : await this.bankingManager.getUnassociatedTransactions();

            if (!unassociated || unassociated.length === 0) {
                this.selectedBankTxKeys.clear();
                this.updateSelectedBankTxUI();

                container.innerHTML = `
                    <div class="inbox-empty-state">
                        <span class="inbox-empty-icon">💳</span>
                        <h3>${I18n.t('NO_UNASSOCIATED_TRANSACTIONS')}</h3>
                        <p>${I18n.t('NO_UNASSOCIATED_TRANSACTIONS_DESC')}</p>
                    </div>
                `;
                return;
            }

            // Retain only selected keys that still exist
            const validKeys = new Set(unassociated.map(item => `${item.accountId}:${item.transaction.transactionId}`));
            for (const key of this.selectedBankTxKeys) {
                if (!validKeys.has(key)) {
                    this.selectedBankTxKeys.delete(key);
                }
            }

            const rowsHtml = unassociated.map(item => {
                const tx = item.transaction;
                const key = `${item.accountId}:${tx.transactionId}`;
                const isSelected = this.selectedBankTxKeys.has(key);
                const dateStr = tx.dateId ? dateStringFromDateNumber(tx.dateId) : (tx.valueDateId ? dateStringFromDateNumber(tx.valueDateId) : '-');
                const rawAmount = Number(tx.amount || 0);
                const amountFormatted = getCurrencyString(rawAmount);
                const amountClass = rawAmount >= 0 ? 'text-success font-semibold' : 'text-danger font-semibold';
                const signPrefix = rawAmount > 0 ? '+' : '';
                const balanceStr = tx.balanceAfter != null ? getCurrencyString(Number(tx.balanceAfter)) : '-';
                const accountDisplay = escapeHtml(item.accountName || item.bankName || `Konto ${item.accountId}`);
                const safeTxText = escapeHtml(tx.text || '-');
                const safeSwishSender = escapeHtml(tx.swishSender || '');
                const safeBankTxId = escapeHtml(tx.bankTransactionId || '');

                return `
                    <tr data-account-id="${item.accountId}" data-tx-id="${tx.transactionId}" class="${isSelected ? 'selected' : ''}">
                        <td class="col-checkbox">
                            <input type="checkbox" class="inbox-tx-checkbox" data-account-id="${item.accountId}" data-tx-id="${tx.transactionId}" ${isSelected ? 'checked' : ''} data-write-action />
                        </td>
                        <td><span class="table-cell-date">${dateStr}</span></td>
                        <td><strong>${accountDisplay}</strong></td>
                        <td>
                            <div>${safeTxText}</div>
                            ${safeSwishSender ? `<div class="text-muted text-xs">Swish: ${safeSwishSender}</div>` : ''}
                            ${safeBankTxId ? `<div class="text-muted text-xs">Ref: ${safeBankTxId}</div>` : ''}
                        </td>
                        <td class="text-right ${amountClass}">
                            ${signPrefix}${amountFormatted}
                        </td>
                        <td class="text-right text-muted">${balanceStr}</td>
                        <td class="text-right flex-end-gap">
                            <button type="button" class="btn btn-primary btn-sm btn-book-bank-tx" title="${I18n.t('BOOK_TRANSACTION_ACTION')}" data-write-action>
                                <span>📝</span> ${I18n.t('BOOK_TRANSACTION_ACTION')}
                            </button>
                            <button type="button" class="btn btn-secondary btn-sm btn-match-bank-tx" title="${I18n.t('MATCH_ACCOUNTING_TRANSACTIONS')}" data-write-action>
                                <span>🔗</span> ${I18n.t('MATCH_EXISTING_TRANSACTIONS')}
                            </button>
                            <button type="button" class="btn btn-danger btn-sm btn-delete-bank-tx" title="${I18n.t('DELETE')}" data-write-action>
                                <span>🗑️</span>
                            </button>
                        </td>
                    </tr>
                `;
            }).join('');

            container.innerHTML = `
                <div class="table-responsive">
                    <table class="table inbox-bank-table">
                        <thead>
                            <tr>
                                <th class="col-checkbox">
                                    <input type="checkbox" id="inbox-select-all-tx" title="${I18n.t('SELECT_ALL') || 'Välj alla'}" data-write-action />
                                </th>
                                <th>${I18n.t('DATE')}</th>
                                <th>${I18n.t('BANK_ACCOUNTS')}</th>
                                <th>${I18n.t('TRANSACTION_TEXT')}</th>
                                <th class="text-right">${I18n.t('AMOUNT')}</th>
                                <th class="text-right">${I18n.t('BALANCE')}</th>
                                <th class="text-right">${I18n.t('ACTIONS') || 'Åtgärder'}</th>
                            </tr>
                        </thead>
                        <tbody>
                            ${rowsHtml}
                        </tbody>
                    </table>
                </div>
            `;

            this.updateSelectedBankTxUI();

            // Bind select all checkbox
            const selectAllCheckbox = container.querySelector('#inbox-select-all-tx') as HTMLInputElement | null;
            if (selectAllCheckbox) {
                selectAllCheckbox.addEventListener('change', () => {
                    const rowCheckboxes = container.querySelectorAll('.inbox-tx-checkbox') as NodeListOf<HTMLInputElement>;
                    if (selectAllCheckbox.checked) {
                        rowCheckboxes.forEach(cb => {
                            cb.checked = true;
                            const accountId = cb.getAttribute('data-account-id');
                            const txId = cb.getAttribute('data-tx-id');
                            if (accountId && txId) {
                                this.selectedBankTxKeys.add(`${accountId}:${txId}`);
                            }
                            cb.closest('tr')?.classList.add(CLASS_SELECTED);
                        });
                    } else {
                        rowCheckboxes.forEach(cb => {
                            cb.checked = false;
                            cb.closest('tr')?.classList.remove(CLASS_SELECTED);
                        });
                        this.selectedBankTxKeys.clear();
                    }
                    this.updateSelectedBankTxUI();
                });
            }

            // Bind individual row checkboxes
            const rowCheckboxes = container.querySelectorAll('.inbox-tx-checkbox') as NodeListOf<HTMLInputElement>;
            rowCheckboxes.forEach(cb => {
                cb.addEventListener('change', () => {
                    const accountId = cb.getAttribute('data-account-id');
                    const txId = cb.getAttribute('data-tx-id');
                    const key = `${accountId}:${txId}`;
                    const row = cb.closest('tr');

                    if (cb.checked) {
                        this.selectedBankTxKeys.add(key);
                        row?.classList.add(CLASS_SELECTED);
                    } else {
                        this.selectedBankTxKeys.delete(key);
                        row?.classList.remove(CLASS_SELECTED);
                    }

                    this.updateSelectedBankTxUI();
                });
            });

            // Bind book single transaction handlers
            const bookButtons = container.querySelectorAll('.btn-book-bank-tx');
            bookButtons.forEach(btn => {
                btn.addEventListener(HTTP_EVENT_CLICK, (e) => {
                    if (this.isReadOnly()) return;
                    const row = (e.target as HTMLElement).closest('tr');
                    if (!row) return;

                    const accountId = Number(row.getAttribute('data-account-id'));
                    const txId = Number(row.getAttribute('data-tx-id'));
                    const found = unassociated.find(u => u.accountId === accountId && u.transaction.transactionId === txId);
                    if (found) {
                        AddTransactionPage.openWithContext(this.pageManager, {
                            bankTransactions: [found]
                        }, 'purchase');
                    }
                });
            });

            // Bind match single bank transaction to existing GL transaction(s) (1:1 or 1:N)
            const matchButtons = container.querySelectorAll('.btn-match-bank-tx');
            matchButtons.forEach(btn => {
                btn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                    if (this.isReadOnly()) return;
                    const row = (e.target as HTMLElement).closest('tr');
                    if (!row) return;

                    const accountId = Number(row.getAttribute('data-account-id'));
                    const txId = Number(row.getAttribute('data-tx-id'));
                    const found = unassociated.find(u => u.accountId === accountId && u.transaction.transactionId === txId);
                    if (!found) return;

                    const accounts = await this.bankingManager.getAccounts();
                    const bankAccount = accounts.find(a => a.accountId === accountId);
                    if (!bankAccount) return;

                    await showMatchAccountingTransactionsModal({
                        accountingManager: this.companyManager.getAccountingManager(),
                        bankingManager: this.bankingManager,
                        bankAccount,
                        bankTransaction: found.transaction,
                        onConfirm: async (selectedGlIds) => {
                            await this.bankingManager.reconcile(accountId, [txId], selectedGlIds);
                            this.selectedBankTxKeys.delete(`${accountId}:${txId}`);
                            await this.loadBankTransactions();
                        },
                    });
                });
            });

            // Bind delete single transaction handlers
            const deleteButtons = container.querySelectorAll('.btn-delete-bank-tx');
            deleteButtons.forEach(btn => {
                btn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                    if (this.isReadOnly()) return;
                    const row = (e.target as HTMLElement).closest('tr');
                    if (!row) return;

                    const accountId = Number(row.getAttribute('data-account-id'));
                    const txId = Number(row.getAttribute('data-tx-id'));

                    const confirmed = await showConfirmationDialog({
                        title: I18n.t('DELETE'),
                        message: I18n.t('CONFIRM_DELETE_TRANSACTION') || 'Är du säker på att du vill ta bort denna bankhändelse?',
                        confirmText: I18n.t('DELETE'),
                        cancelText: I18n.t('CANCEL')
                    });

                    if (!confirmed) return;

                    try {
                        await this.bankingManager.deleteBankTransaction(accountId, txId);
                        this.selectedBankTxKeys.delete(`${accountId}:${txId}`);
                        await this.loadBankTransactions();
                    } catch (err: any) {
                        console.error("Failed to delete bank transaction:", err);
                        alert(err?.message || I18n.t('ERROR_DELETE_FAILED'));
                    }
                });
            });

            this.applyReadOnlyState();
        } catch (err: any) {
            console.error("Failed to load unassociated bank transactions:", err);
            container.innerHTML = `
                <div class="inbox-error-message">
                    <p class="text-danger">${escapeHtml(err?.message) || I18n.t('FAILED_TO_CONNECT')}</p>
                </div>
            `;
        }
    }
}
