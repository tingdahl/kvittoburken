import { TransactionDraft, AttachedBankTransaction } from "../transaction_draft.js";
import { files } from "../../../../proto/compiled_proto.js";

export interface ValidationResult {
    valid: boolean;
    error?: string;
}

export interface WorkflowContext {
    bankTransactions?: AttachedBankTransaction[];
    attachedFiles?: files.IFileMetadataProto[];
    pendingFiles?: File[];
    initialDate?: string;
    initialDescription?: string;
    initialGrossAmount?: number; // in integer ören / cents
}

export interface TransactionWorkflow {
    readonly id: string;
    readonly titleKey: string;
    readonly descriptionKey: string;
    readonly categoryKey?: string;
    readonly icon?: string;

    initFromContext?(context: WorkflowContext, draft: TransactionDraft): void;

    mount(
        container: HTMLElement,
        draft: TransactionDraft,
        onDraftChange: () => void
    ): Promise<void> | void;

    unmount(): void;

    validate(): ValidationResult;

    reset(): void;
}
