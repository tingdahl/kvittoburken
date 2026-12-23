import { PanelHandler, PageManager } from "@tingdahl/tsutils/ui";
import { I18n } from "../../../core/i18n.js";
import { AccountingManager } from "../accounting_manager.js";
import { TransactionDraft } from "./transaction_draft.js";
import { TransactionWorkflow, WorkflowContext } from "./workflows/workflow.js";
import { ManualWorkflow } from "./workflows/manual_workflow.js";
import { PurchaseWorkflow } from "./workflows/purchase_workflow.js";
import { HTTP_EVENT_CLICK, CLASS_ACTIVE, CLASS_HIDDEN } from "../../../core/common.js";
import { isReadOnlyMode, applyReadOnlyControlState } from "../../../core/read_only.js";

export class AddTransactionPage extends PanelHandler {
    private static pendingContext: { context: WorkflowContext; workflowId?: string } | null = null;

    private accountingManager: AccountingManager;
    private pageManager: PageManager;
    private draft: TransactionDraft;
    private workflows: TransactionWorkflow[];
    private activeWorkflow: TransactionWorkflow;

    private panelElement: HTMLElement | null = null;
    private workflowPickerContainer: HTMLElement | null = null;
    private workflowMountContainer: HTMLElement | null = null;
    private totalDebitEl: HTMLElement | null = null;
    private totalCreditEl: HTMLElement | null = null;
    private balanceBadgeEl: HTMLElement | null = null;
    private saveButton: HTMLButtonElement | null = null;
    private cancelButton: HTMLButtonElement | null = null;
    private statusMessageEl: HTMLElement | null = null;

    private isPickerOpen: boolean = false;
    private pickerSearchQuery: string = '';
    private outsideClickListener: ((e: MouseEvent) => void) | null = null;

    public static openWithContext(pageManager: PageManager, context: WorkflowContext, workflowId: string = 'purchase'): void {
        AddTransactionPage.pendingContext = { context, workflowId };
        pageManager.showPanel('add-transaction-panel');
    }

    constructor(accountingManager: AccountingManager, pageManager: PageManager) {
        super('add-transaction-panel');
        this.accountingManager = accountingManager;
        this.pageManager = pageManager;
        this.draft = new TransactionDraft();

        const purchaseWorkflow = new PurchaseWorkflow(this.accountingManager);
        const manualWorkflow = new ManualWorkflow(this.accountingManager);
        this.workflows = [purchaseWorkflow, manualWorkflow];
        this.activeWorkflow = purchaseWorkflow;
    }

    async init(): Promise<void> {
        await super.init();
        this.panelElement = document.getElementById(this.id);
        if (!this.panelElement) return;

        this.renderPanelSkeleton();
        this.bindElements();
        this.attachEventListeners();
    }

    async refresh(): Promise<void> {
        this.clearStatus();
        this.isPickerOpen = false;
        this.pickerSearchQuery = '';
        if (this.saveButton) {
            this.saveButton.textContent = I18n.t('BOOK_TRANSACTION');
        }

        // Unmount before resetting all workflows so stale internal fields (e.g. PurchaseWorkflow amounts)
        // never leak into the next visit or trigger renders while unmounted.
        this.activeWorkflow.unmount();
        for (const wf of this.workflows) {
            wf.reset();
        }
        this.draft.reset();

        if (AddTransactionPage.pendingContext) {
            const { context, workflowId } = AddTransactionPage.pendingContext;
            AddTransactionPage.pendingContext = null;

            const targetWorkflow = this.workflows.find(w => w.id === workflowId) || this.workflows[0];
            this.activeWorkflow = targetWorkflow;

            if (this.activeWorkflow.initFromContext) {
                this.activeWorkflow.initFromContext(context, this.draft);
            }
        }

        this.renderWorkflowPicker();
        await this.mountActiveWorkflow();
        this.updateSummary();
    }

    private renderPanelSkeleton(): void {
        if (!this.panelElement) return;

        this.panelElement.innerHTML = `
            <div class="panel-header-row add-tx-header-row">
                <div class="header-titles">
                    <h1 data-i18n="ADD_TRANSACTION">${I18n.t('ADD_TRANSACTION')}</h1>
                    <p class="panel-subtitle" data-i18n="ADD_TRANSACTION_SUBTITLE">${I18n.t('ADD_TRANSACTION_SUBTITLE')}</p>
                </div>
                <div class="workflow-picker-wrapper" id="tx-workflow-picker-wrapper"></div>
            </div>

            <div id="tx-status-message" class="tx-status-message hidden"></div>

            <div id="tx-workflow-container" class="tx-workflow-container"></div>

            <div class="transaction-footer-bar">
                <div class="transaction-totals-group">
                    <div class="total-item">
                        <span class="total-label" data-i18n="SUM_DEBIT">${I18n.t('SUM_DEBIT')}:</span>
                        <span id="tx-total-debit" class="total-value">0,00 kr</span>
                    </div>
                    <div class="total-item">
                        <span class="total-label" data-i18n="SUM_CREDIT">${I18n.t('SUM_CREDIT')}:</span>
                        <span id="tx-total-credit" class="total-value">0,00 kr</span>
                    </div>
                    <div id="tx-balance-badge" class="balance-badge unbalanced">
                        <span class="badge-icon">●</span> <span class="badge-text">${I18n.t('UNBALANCED')}</span>
                    </div>
                </div>

                <div class="transaction-actions-group">
                    <button type="button" id="tx-cancel-button" class="btn btn-secondary" data-i18n="CANCEL">
                        ${I18n.t('CANCEL')}
                    </button>
                    <button type="button" id="tx-save-button" class="btn btn-primary" disabled data-i18n="BOOK_TRANSACTION">
                        ${I18n.t('BOOK_TRANSACTION')}
                    </button>
                </div>
            </div>
        `;
    }

    private bindElements(): void {
        if (!this.panelElement) return;

        this.workflowPickerContainer = this.panelElement.querySelector('#tx-workflow-picker-wrapper');
        this.workflowMountContainer = this.panelElement.querySelector('#tx-workflow-container');
        this.totalDebitEl = this.panelElement.querySelector('#tx-total-debit');
        this.totalCreditEl = this.panelElement.querySelector('#tx-total-credit');
        this.balanceBadgeEl = this.panelElement.querySelector('#tx-balance-badge');
        this.saveButton = this.panelElement.querySelector('#tx-save-button');
        this.cancelButton = this.panelElement.querySelector('#tx-cancel-button');
        this.statusMessageEl = this.panelElement.querySelector('#tx-status-message');
    }

    private attachEventListeners(): void {
        if (this.cancelButton) {
            this.cancelButton.addEventListener(HTTP_EVENT_CLICK, () => {
                this.draft.reset();
                this.pageManager.showPanel('transactions-panel');
            });
        }

        if (this.saveButton) {
            this.saveButton.addEventListener(HTTP_EVENT_CLICK, () => this.handleSave());
        }

        if (this.outsideClickListener) {
            document.removeEventListener('click', this.outsideClickListener);
        }
        this.outsideClickListener = (e: MouseEvent) => {
            if (!this.isPickerOpen) return;
            const target = e.target as HTMLElement;
            if (this.workflowPickerContainer && !this.workflowPickerContainer.contains(target)) {
                this.closePicker();
            }
        };
        document.addEventListener('click', this.outsideClickListener);

        this.renderWorkflowPicker();
    }

    private renderWorkflowPicker(): void {
        if (!this.workflowPickerContainer) return;

        const activeTitle = I18n.t(this.activeWorkflow.titleKey);
        const activeSub = I18n.t(this.activeWorkflow.descriptionKey);
        const activeIcon = this.activeWorkflow.icon || '📝';

        this.workflowPickerContainer.innerHTML = `
            <div class="workflow-picker-dropdown ${this.isPickerOpen ? 'open' : ''}" id="tx-workflow-picker">
                <button type="button" class="btn-workflow-trigger" id="btn-toggle-workflow-picker" title="${I18n.t('CHANGE_WORKFLOW')}">
                    <span class="wf-trigger-icon">${activeIcon}</span>
                    <div class="wf-trigger-text">
                        <span class="wf-trigger-title">${activeTitle}</span>
                        <span class="wf-trigger-sub">${activeSub}</span>
                    </div>
                    <span class="wf-trigger-arrow">${this.isPickerOpen ? '▲' : '▼'}</span>
                </button>

                <div class="workflow-picker-menu ${this.isPickerOpen ? '' : 'hidden'}" id="tx-workflow-menu">
                    <div class="workflow-picker-search-box">
                        <span class="search-icon">🔍</span>
                        <input type="text" class="form-input workflow-picker-search-input" id="tx-workflow-search"
                               placeholder="${I18n.t('SEARCH_WORKFLOW_PLACEHOLDER')}"
                               value="${this.pickerSearchQuery}" />
                    </div>
                    <div class="workflow-picker-list" id="tx-workflow-list"></div>
                </div>
            </div>
        `;

        this.bindPickerEvents();
        this.renderWorkflowList();
    }

    private bindPickerEvents(): void {
        const triggerBtn = this.workflowPickerContainer?.querySelector('#btn-toggle-workflow-picker');
        if (triggerBtn) {
            triggerBtn.addEventListener(HTTP_EVENT_CLICK, (e) => {
                e.stopPropagation();
                this.togglePicker();
            });
        }

        const searchInput = this.workflowPickerContainer?.querySelector('#tx-workflow-search') as HTMLInputElement | null;
        if (searchInput) {
            searchInput.addEventListener('input', () => {
                this.pickerSearchQuery = searchInput.value;
                this.renderWorkflowList();
            });
            if (this.isPickerOpen) {
                setTimeout(() => searchInput.focus(), 50);
            }
        }
    }

    private togglePicker(): void {
        this.isPickerOpen = !this.isPickerOpen;
        this.renderWorkflowPicker();
    }

    private closePicker(): void {
        if (this.isPickerOpen) {
            this.isPickerOpen = false;
            this.pickerSearchQuery = '';
            this.renderWorkflowPicker();
        }
    }

    private renderWorkflowList(): void {
        const listEl = this.workflowPickerContainer?.querySelector('#tx-workflow-list') as HTMLElement | null;
        if (!listEl) return;

        const q = this.pickerSearchQuery.toLowerCase().trim();
        const filtered = this.workflows.filter(wf => {
            if (!q) return true;
            const title = I18n.t(wf.titleKey).toLowerCase();
            const desc = I18n.t(wf.descriptionKey).toLowerCase();
            const cat = wf.categoryKey ? I18n.t(wf.categoryKey).toLowerCase() : '';
            return title.includes(q) || desc.includes(q) || cat.includes(q);
        });

        if (filtered.length === 0) {
            listEl.innerHTML = `<div class="workflow-picker-empty text-muted">Inga processer matchade sökningen</div>`;
            return;
        }

        // Group by category
        const groups = new Map<string, TransactionWorkflow[]>();
        filtered.forEach(wf => {
            const catKey = wf.categoryKey || 'WORKFLOW_CATEGORY_MANUAL';
            const arr = groups.get(catKey) || [];
            arr.push(wf);
            groups.set(catKey, arr);
        });

        let html = '';
        for (const [catKey, wfs] of groups.entries()) {
            const catTitle = I18n.t(catKey);
            html += `
                <div class="workflow-picker-group">
                    <div class="workflow-group-header">${catTitle}</div>
                    ${wfs.map(wf => {
                        const isCurrent = wf.id === this.activeWorkflow.id;
                        const title = I18n.t(wf.titleKey);
                        const desc = I18n.t(wf.descriptionKey);
                        const icon = wf.icon || '📝';

                        return `
                            <button type="button" class="workflow-picker-item ${isCurrent ? 'active' : ''}" data-wf-id="${wf.id}">
                                <span class="wf-item-icon">${icon}</span>
                                <div class="wf-item-content">
                                    <div class="wf-item-title">${title}</div>
                                    <div class="wf-item-desc">${desc}</div>
                                </div>
                                ${isCurrent ? '<span class="wf-item-check">✓</span>' : ''}
                            </button>
                        `;
                    }).join('')}
                </div>
            `;
        }

        listEl.innerHTML = html;

        // Bind clicks on items
        const itemButtons = listEl.querySelectorAll('.workflow-picker-item');
        itemButtons.forEach(btn => {
            btn.addEventListener(HTTP_EVENT_CLICK, async (e) => {
                e.stopPropagation();
                const wfId = (e.currentTarget as HTMLElement).getAttribute('data-wf-id');
                const selectedWf = this.workflows.find(w => w.id === wfId);
                if (selectedWf) {
                    this.closePicker();
                    if (this.activeWorkflow.id !== selectedWf.id) {
                        this.activeWorkflow.unmount();
                        this.activeWorkflow = selectedWf;
                        this.renderWorkflowPicker();
                        await this.mountActiveWorkflow();
                        this.updateSummary();
                    }
                }
            });
        });
    }

    private isReadOnly(): boolean {
        return isReadOnlyMode(this.accountingManager.companyManager?.getCompanyId?.() ?? undefined);
    }

    private async mountActiveWorkflow(): Promise<void> {
        if (!this.workflowMountContainer) return;
        await this.activeWorkflow.mount(
            this.workflowMountContainer,
            this.draft,
            () => this.updateSummary()
        );
        applyReadOnlyControlState(this.workflowMountContainer, this.isReadOnly());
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

        const validation = this.activeWorkflow.validate();
        const isBalanced = this.draft.isBalanced;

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
            this.saveButton.disabled = readOnly || !validation.valid;
            if (readOnly) {
                this.saveButton.title = I18n.t('ERROR_SUBSCRIPTION_REQUIRED');
            } else {
                this.saveButton.removeAttribute('title');
            }
        }
    }

    private async handleSave(): Promise<void> {
        if (this.isReadOnly()) return;
        const validation = this.activeWorkflow.validate();
        if (!validation.valid) {
            this.showStatus(validation.error || I18n.t('ERROR_INVALID_TRANSACTION'), true);
            return;
        }

        if (this.saveButton) {
            this.saveButton.disabled = true;
            this.saveButton.textContent = I18n.t('SAVING');
        }

        try {
            const filesToUpload = [...this.draft.pendingFiles];
            const unassignedToAttach = [...this.draft.attachedUnassignedFiles];
            const bankTransactionsToReconcile = [...this.draft.attachedBankTransactions];
            const created = await this.accountingManager.createTransactions([this.draft]);
            const txId = created[0]?.transactionId;

            if (txId) {
                const filesManager = this.accountingManager.companyManager.getFilesManager();
                const bankingManager = this.accountingManager.companyManager.getBankingManager();
                if (filesToUpload.length > 0) {
                    for (const file of filesToUpload) {
                        try {
                            await filesManager.uploadFile(file, {
                                type: 1, // ReferenceType.TRANSACTION
                                id: txId
                            });
                        } catch (uploadErr) {
                            console.error("Failed to upload attached file:", uploadErr);
                        }
                    }
                }
                if (unassignedToAttach.length > 0) {
                    for (const unassigned of unassignedToAttach) {
                        if (unassigned.fileId !== undefined && unassigned.fileId !== null) {
                            try {
                                await filesManager.setFileReference(unassigned.fileId, {
                                    type: 1, // ReferenceType.TRANSACTION
                                    id: txId
                                });
                            } catch (attachErr) {
                                console.error("Failed to attach unassigned file:", attachErr);
                            }
                        }
                    }
                }
                if (bankTransactionsToReconcile.length > 0) {
                    const toLinkByAccount = new Map<number, number[]>();
                    for (const curr of bankTransactionsToReconcile) {
                        if (curr.transaction.transactionId != null) {
                            const accId = curr.accountId ?? 0;
                            const list = toLinkByAccount.get(accId) || [];
                            list.push(curr.transaction.transactionId);
                            toLinkByAccount.set(accId, list);
                        }
                    }
                    for (const [accId, txIds] of toLinkByAccount.entries()) {
                        if (txIds.length > 0) {
                            try {
                                await bankingManager.reconcile(accId, txIds, [txId]);
                            } catch (reconcileErr) {
                                console.error("Failed to reconcile bank transactions:", reconcileErr);
                            }
                        }
                    }
                }
            }

            this.showStatus(I18n.t('TRANSACTION_SAVED_SUCCESS'), false);
            this.draft.reset();
            if (this.saveButton) {
                this.saveButton.textContent = I18n.t('BOOK_TRANSACTION');
            }

            // Redirect back to transactions panel after short delay
            setTimeout(() => {
                this.pageManager.showPanel('transactions-panel');
            }, 500);
        } catch (error: any) {
            console.error("Failed to save transaction:", error);
            this.showStatus(error?.message || I18n.t('ERROR_SAVE_FAILED'), true);
            if (this.saveButton) {
                this.saveButton.disabled = false;
                this.saveButton.textContent = I18n.t('BOOK_TRANSACTION');
            }
        }
    }

    private showStatus(message: string, isError: boolean): void {
        if (!this.statusMessageEl) return;
        this.statusMessageEl.textContent = message;
        this.statusMessageEl.className = `tx-status-message ${isError ? 'error' : 'success'}`;
        this.statusMessageEl.style.display = 'block';
    }

    private clearStatus(): void {
        if (!this.statusMessageEl) return;
        this.statusMessageEl.textContent = '';
        this.statusMessageEl.style.display = 'none';
    }
}
