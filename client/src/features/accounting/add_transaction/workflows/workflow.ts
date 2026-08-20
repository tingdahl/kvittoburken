import { TransactionDraft } from "../transaction_draft.js";

export interface ValidationResult {
    valid: boolean;
    error?: string;
}

export interface TransactionWorkflow {
    readonly id: string;
    readonly titleKey: string;
    readonly descriptionKey: string;

    mount(
        container: HTMLElement,
        draft: TransactionDraft,
        onDraftChange: () => void
    ): Promise<void> | void;

    unmount(): void;

    validate(): ValidationResult;

    reset(): void;
}
