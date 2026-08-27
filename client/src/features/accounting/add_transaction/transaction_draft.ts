import { accounting, files, banking } from "../../../proto/compiled_proto.js";

export interface AccountMutation {
    id: string;
    accountNumber: number | null;
    debit: number;   // in integer ören / cents (positive)
    credit: number;  // in integer ören / cents (positive)
}

export interface AttachedBankTransaction {
    accountId: number;
    accountName: string;
    bankName: string;
    transaction: banking.IBankTransactionProto;
}

export class TransactionDraft {
    public date: string; // YYYY-MM-DD
    public description: string;
    public mutations: AccountMutation[];
    public pendingFiles: File[] = [];
    public attachedUnassignedFiles: files.IFileMetadataProto[] = [];
    public attachedBankTransactions: AttachedBankTransaction[] = [];

    constructor() {
        const today = new Date();
        this.date = today.toISOString().split('T')[0];
        this.description = '';
        this.mutations = [
            { id: crypto.randomUUID(), accountNumber: null, debit: 0, credit: 0 },
            { id: crypto.randomUUID(), accountNumber: null, debit: 0, credit: 0 }
        ];
        this.pendingFiles = [];
        this.attachedUnassignedFiles = [];
        this.attachedBankTransactions = [];
    }

    reset(): void {
        const today = new Date();
        this.date = today.toISOString().split('T')[0];
        this.description = '';
        this.mutations = [
            { id: crypto.randomUUID(), accountNumber: null, debit: 0, credit: 0 },
            { id: crypto.randomUUID(), accountNumber: null, debit: 0, credit: 0 }
        ];
        this.pendingFiles = [];
        this.attachedUnassignedFiles = [];
        this.attachedBankTransactions = [];
    }

    get totalDebit(): number {
        return this.mutations.reduce((sum, m) => sum + (m.debit || 0), 0);
    }

    get totalCredit(): number {
        return this.mutations.reduce((sum, m) => sum + (m.credit || 0), 0);
    }

    get balanceDiff(): number {
        return this.totalDebit - this.totalCredit;
    }

    get isBalanced(): boolean {
        return this.totalDebit > 0 && this.totalDebit === this.totalCredit;
    }

    getDateId(): number {
        if (!this.date) return 0;
        const parts = this.date.split('-').map(Number);
        if (parts.length !== 3 || isNaN(parts[0]) || isNaN(parts[1]) || isNaN(parts[2])) return 0;
        return parts[0] * 10000 + parts[1] * 100 + parts[2];
    }

    toColumnsMap(): Record<number, number> {
        const cols: Record<number, number> = {};
        for (const m of this.mutations) {
            if (m.accountNumber) {
                const net = (m.debit || 0) - (m.credit || 0);
                if (net !== 0) {
                    cols[m.accountNumber] = (cols[m.accountNumber] || 0) + net;
                }
            }
        }
        return cols;
    }

    clone(): TransactionDraft {
        const copy = new TransactionDraft();
        copy.date = this.date;
        copy.description = this.description;
        copy.mutations = this.mutations.map(m => ({ ...m }));
        copy.pendingFiles = [...this.pendingFiles];
        copy.attachedUnassignedFiles = [...this.attachedUnassignedFiles];
        copy.attachedBankTransactions = this.attachedBankTransactions.map(t => ({
            ...t,
            transaction: { ...t.transaction },
        }));
        return copy;
    }

    static fromProto(row: accounting.ITransactionRowProto): TransactionDraft {
        const draft = new TransactionDraft();
        draft.description = row.description || '';

        if (row.dateId && row.dateId > 0) {
            const dateStr = String(row.dateId);
            if (dateStr.length === 8) {
                const year = dateStr.substring(0, 4);
                const month = dateStr.substring(4, 6);
                const day = dateStr.substring(6, 8);
                draft.date = `${year}-${month}-${day}`;
            }
        } else {
            draft.date = '';
        }

        draft.mutations = [];
        if (row.columns) {
            for (const [accountStr, val] of Object.entries(row.columns)) {
                const accNum = parseInt(accountStr, 10);
                if (!isNaN(accNum)) {
                    const amount = Number(val);
                    draft.mutations.push({
                        id: crypto.randomUUID(),
                        accountNumber: accNum,
                        debit: amount > 0 ? amount : 0,
                        credit: amount < 0 ? -amount : 0
                    });
                }
            }
        }

        // Ensure at least 2 rows
        while (draft.mutations.length < 2) {
            draft.mutations.push({
                id: crypto.randomUUID(),
                accountNumber: null,
                debit: 0,
                credit: 0
            });
        }

        return draft;
    }
}
