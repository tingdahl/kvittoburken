import { AccountingManager } from "../../accounting_manager.js";
import { TransactionDraft } from "../transaction_draft.js";
import { TransactionWorkflow, ValidationResult, WorkflowContext } from "./workflow.js";
import { TransactionEditor } from "../../transaction_editor/transaction_editor.js";
import { dateStringFromDateNumber } from "../../../../core/utils.js";

export class ManualWorkflow implements TransactionWorkflow {
    readonly id = 'manual';
    readonly titleKey = 'MANUAL_ENTRY';
    readonly descriptionKey = 'MANUAL_ENTRY_DESC';
    readonly categoryKey = 'WORKFLOW_CATEGORY_MANUAL';
    readonly icon = '✏️';

    private accountingManager: AccountingManager;
    private container: HTMLElement | null = null;
    private draft: TransactionDraft | null = null;
    private onDraftChange: (() => void) | null = null;
    private editor: TransactionEditor | null = null;

    constructor(accountingManager: AccountingManager) {
        this.accountingManager = accountingManager;
    }

    initFromContext(context: WorkflowContext, draft: TransactionDraft): void {
        if (context.bankTransactions && context.bankTransactions.length > 0) {
            draft.attachedBankTransactions = [...context.bankTransactions];
            if (!draft.description && context.bankTransactions[0].transaction.text) {
                draft.description = context.bankTransactions[0].transaction.text;
            }
            const dateId = context.bankTransactions[0].transaction.dateId || context.bankTransactions[0].transaction.valueDateId;
            if (dateId) {
                draft.date = dateStringFromDateNumber(dateId);
            }
        }

        if (context.attachedFiles && context.attachedFiles.length > 0) {
            draft.attachedUnassignedFiles = [...context.attachedFiles];
            if (!draft.description && context.attachedFiles[0].name) {
                const nameWithoutExt = context.attachedFiles[0].name.replace(/\.[^/.]+$/, "");
                draft.description = nameWithoutExt;
            }
        }

        if (context.pendingFiles && context.pendingFiles.length > 0) {
            draft.pendingFiles = [...context.pendingFiles];
        }

        if (context.initialDate) {
            draft.date = context.initialDate;
        }
        if (context.initialDescription) {
            draft.description = context.initialDescription;
        }
    }

    async mount(
        container: HTMLElement,
        draft: TransactionDraft,
        onDraftChange: () => void
    ): Promise<void> {
        this.container = container;
        this.draft = draft;
        this.onDraftChange = onDraftChange;

        this.editor = new TransactionEditor(this.accountingManager, this.draft, {
            mode: 'create',
            showDate: true,
            showDescription: true,
            renderFooter: false,
            onChange: () => {
                if (this.onDraftChange) {
                    this.onDraftChange();
                }
            }
        });

        await this.editor.mount(this.container);
    }

    unmount(): void {
        if (this.editor) {
            this.editor.unmount();
            this.editor = null;
        }
        if (this.container) {
            this.container.innerHTML = '';
        }
        this.container = null;
        this.draft = null;
        this.onDraftChange = null;
    }

    reset(): void {
        if (this.draft) {
            this.draft.reset();
        }
        if (this.editor && this.draft) {
            this.editor.setDraft(this.draft);
        }
    }

    validate(): ValidationResult {
        if (!this.editor) {
            return { valid: false, error: 'Editor not initialized' };
        }
        return this.editor.validate();
    }
}
