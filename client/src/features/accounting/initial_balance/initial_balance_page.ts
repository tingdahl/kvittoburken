import { PanelHandler, PageManager } from "../../../core/pagemanager.js";
import { I18n } from "../../../core/i18n.js";
import { CompanyManager } from "../../company/company_manager.js";
import { TransactionDraft } from "../add_transaction/transaction_draft.js";
import { TransactionEditor } from "../transaction_editor/transaction_editor.js";

export class InitialBalancePage extends PanelHandler {
    private companyManager: CompanyManager;
    private pageManager: PageManager;
    private editor: TransactionEditor | null = null;
    private editorContainer: HTMLElement | null = null;

    constructor(companyManager: CompanyManager, pageManager: PageManager) {
        super('initial-balance-panel');
        this.companyManager = companyManager;
        this.pageManager = pageManager;
    }

    async init(): Promise<void> {
        await super.init();
        const panel = document.getElementById(this.id);
        if (!panel) return;

        panel.innerHTML = `
            <div class="panel-header-row">
                <div>
                    <h1 data-i18n="INITIAL_BALANCE">${I18n.t('INITIAL_BALANCE')}</h1>
                    <p class="panel-subtitle" data-i18n="INITIAL_BALANCE_SUBTITLE">${I18n.t('INITIAL_BALANCE_SUBTITLE')}</p>
                </div>
            </div>
            <div id="initial-balance-editor-container" class="initial-balance-editor-container"></div>
        `;

        this.editorContainer = panel.querySelector('#initial-balance-editor-container');
    }

    async refresh(): Promise<void> {
        if (!this.editorContainer) {
            const panel = document.getElementById(this.id);
            this.editorContainer = panel?.querySelector('#initial-balance-editor-container') || null;
        }
        if (!this.editorContainer) return;

        if (this.editor) {
            this.editor.unmount();
            this.editor = null;
        }

        const txManager = this.companyManager.getTransactionsManager();
        let existingIB = null;
        try {
            existingIB = await txManager.getInitialBalance();
        } catch (e) {
            console.error("Failed to load initial balance:", e);
        }

        let draft: TransactionDraft;
        let isExisting = false;
        if (existingIB && existingIB.columns && Object.keys(existingIB.columns).length > 0) {
            draft = TransactionDraft.fromProto(existingIB);
            draft.description = existingIB.description || I18n.t('INITIAL_BALANCE');
            isExisting = true;
        } else {
            draft = new TransactionDraft();
            draft.date = '';
            draft.description = I18n.t('INITIAL_BALANCE');
        }

        const warningBannerHtml = `
            <div class="warning-banner-content">
                <span class="warning-icon">⚠️</span>
                <div>
                    <strong>${I18n.t('INITIAL_BALANCE_WARNING_TITLE')}</strong>
                    <p>${I18n.t('INITIAL_BALANCE_WARNING_TEXT')}</p>
                </div>
            </div>
        `;

        this.editor = new TransactionEditor(this.companyManager.getChartOfAccounts(), draft, {
            mode: 'initial_balance',
            showDate: false,
            showDescription: false,
            defaultDescription: I18n.t('INITIAL_BALANCE'),
            warningBannerHtml,
            saveButtonTextKey: 'SAVE_INITIAL_BALANCE',
            renderFooter: true,
            allowCancel: true,
            beforeCommit: async () => {
                // If modifying an existing initial balance, require explicit confirmation
                const msg = isExisting
                    ? I18n.t('INITIAL_BALANCE_MODIFY_CONFIRM')
                    : I18n.t('INITIAL_BALANCE_SAVE_CONFIRM');
                return window.confirm(msg);
            },
            onSave: async (savedDraft) => {
                await txManager.saveInitialBalance(savedDraft);
                this.editor?.showStatus(I18n.t('INITIAL_BALANCE_SAVED_SUCCESS'), false);
                isExisting = true;
            },
            onCancel: () => {
                this.pageManager.showPanel('transactions-panel');
            }
        });

        await this.editor.mount(this.editorContainer);
    }
}
