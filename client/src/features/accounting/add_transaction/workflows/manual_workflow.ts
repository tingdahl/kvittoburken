import { ChartOfAccounts } from "../../accounts_manager.js";
import { TransactionDraft } from "../transaction_draft.js";
import { TransactionWorkflow, ValidationResult } from "./workflow.js";
import { TransactionEditor } from "../../transaction_editor/transaction_editor.js";

export class ManualWorkflow implements TransactionWorkflow {
    readonly id = 'manual';
    readonly titleKey = 'MANUAL_ENTRY';
    readonly descriptionKey = 'MANUAL_ENTRY_DESC';

    private chartOfAccounts: ChartOfAccounts;
    private container: HTMLElement | null = null;
    private draft: TransactionDraft | null = null;
    private onDraftChange: (() => void) | null = null;
    private editor: TransactionEditor | null = null;

    constructor(chartOfAccounts: ChartOfAccounts) {
        this.chartOfAccounts = chartOfAccounts;
    }

    async mount(
        container: HTMLElement,
        draft: TransactionDraft,
        onDraftChange: () => void
    ): Promise<void> {
        this.container = container;
        this.draft = draft;
        this.onDraftChange = onDraftChange;

        this.editor = new TransactionEditor(this.chartOfAccounts, this.draft, {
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

