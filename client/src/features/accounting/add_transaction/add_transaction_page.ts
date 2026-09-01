import { PanelHandler, PageManager } from "../../../core/pagemanager.js";
import { I18n } from "../../../core/i18n.js";
import { AccountingManager } from "../accounting_manager.js";
import { TransactionDraft } from "./transaction_draft.js";
import { TransactionWorkflow } from "./workflows/workflow.js";
import { ManualWorkflow } from "./workflows/manual_workflow.js";
import { HTTP_EVENT_CLICK, CLASS_ACTIVE } from "../../../core/common.js";

export class AddTransactionPage extends PanelHandler {
    private accountingManager: AccountingManager;
    private pageManager: PageManager;
    private draft: TransactionDraft;
    private workflows: TransactionWorkflow[];
    private activeWorkflow: TransactionWorkflow;

    private panelElement: HTMLElement | null = null;
    private tabsContainer: HTMLElement | null = null;
    private workflowMountContainer: HTMLElement | null = null;
    private totalDebitEl: HTMLElement | null = null;
    private totalCreditEl: HTMLElement | null = null;
    private balanceBadgeEl: HTMLElement | null = null;
    private saveButton: HTMLButtonElement | null = null;
    private cancelButton: HTMLButtonElement | null = null;
    private statusMessageEl: HTMLElement | null = null;

    constructor(accountingManager: AccountingManager, pageManager: PageManager) {
        super('add-transaction-panel');
        this.accountingManager = accountingManager;
        this.pageManager = pageManager;
        this.draft = new TransactionDraft();

        const manualWorkflow = new ManualWorkflow(this.accountingManager);
        this.workflows = [manualWorkflow];
        this.activeWorkflow = manualWorkflow;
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
        this.draft.reset();
        this.clearStatus();
        await this.mountActiveWorkflow();
        this.updateSummary();
    }

    private renderPanelSkeleton(): void {
        if (!this.panelElement) return;

        this.panelElement.innerHTML = `
            <div class="panel-header-row">
                <div>
                    <h1 data-i18n="ADD_TRANSACTION">${I18n.t('ADD_TRANSACTION')}</h1>
                    <p class="panel-subtitle" data-i18n="ADD_TRANSACTION_SUBTITLE">${I18n.t('ADD_TRANSACTION_SUBTITLE')}</p>
                </div>
                <div class="workflow-tabs" id="tx-workflow-tabs"></div>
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

        this.tabsContainer = this.panelElement.querySelector('#tx-workflow-tabs');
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

        this.renderWorkflowTabs();
    }

    private renderWorkflowTabs(): void {
        if (!this.tabsContainer) return;

        this.tabsContainer.innerHTML = '';
        this.workflows.forEach(wf => {
            const btn = document.createElement('button');
            btn.type = 'button';
            btn.className = `workflow-tab-btn ${wf.id === this.activeWorkflow.id ? CLASS_ACTIVE : ''}`;
            btn.textContent = I18n.t(wf.titleKey);
            btn.title = I18n.t(wf.descriptionKey);

            btn.addEventListener(HTTP_EVENT_CLICK, async () => {
                if (this.activeWorkflow.id !== wf.id) {
                    this.activeWorkflow.unmount();
                    this.activeWorkflow = wf;
                    this.renderWorkflowTabs();
                    await this.mountActiveWorkflow();
                    this.updateSummary();
                }
            });

            this.tabsContainer!.appendChild(btn);
        });
    }

    private async mountActiveWorkflow(): Promise<void> {
        if (!this.workflowMountContainer) return;
        await this.activeWorkflow.mount(
            this.workflowMountContainer,
            this.draft,
            () => this.updateSummary()
        );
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
            this.saveButton.disabled = !validation.valid;
        }
    }

    private async handleSave(): Promise<void> {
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
