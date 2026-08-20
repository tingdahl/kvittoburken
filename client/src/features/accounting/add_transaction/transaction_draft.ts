export interface AccountMutation {
    id: string;
    accountNumber: number | null;
    debit: number;   // in integer ören / cents (positive)
    credit: number;  // in integer ören / cents (positive)
}

export class TransactionDraft {
    public date: string; // YYYY-MM-DD
    public description: string;
    public mutations: AccountMutation[];

    constructor() {
        const today = new Date();
        this.date = today.toISOString().split('T')[0];
        this.description = '';
        this.mutations = [
            { id: crypto.randomUUID(), accountNumber: null, debit: 0, credit: 0 },
            { id: crypto.randomUUID(), accountNumber: null, debit: 0, credit: 0 }
        ];
    }

    reset(): void {
        const today = new Date();
        this.date = today.toISOString().split('T')[0];
        this.description = '';
        this.mutations = [
            { id: crypto.randomUUID(), accountNumber: null, debit: 0, credit: 0 },
            { id: crypto.randomUUID(), accountNumber: null, debit: 0, credit: 0 }
        ];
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
}
