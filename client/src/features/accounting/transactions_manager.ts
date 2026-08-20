import { transactions } from "../../proto/compiled_proto.js";
import { fetchSignedUrlData } from "../../core/utils.js";
import type { CompanyManager } from "../company/company_manager.js";

export class TransactionManager {
    private cache: transactions.ITransactionRowProto[] | null = null;
    public companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.cache = [];
        this.companyManager = companyManager;
    }

    async getTransactions(forceRefresh: boolean = false): Promise<transactions.ITransactionRowProto[]> {
        if (this.cache && !forceRefresh) {
            return this.cache;
        }

        await this.fetchTransactions();
        return this.cache || [];
    }

    async createTransaction(draft: import("./add_transaction/transaction_draft.js").TransactionDraft): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        const rowMsg = transactions.TransactionRowProto.create({
            dateId: draft.getDateId(),
            description: draft.description,
            columns: draft.toColumnsMap()
        });

        const encoded = transactions.TransactionRowProto.encode(rowMsg).finish();

        const response = await fetch(`/api/v1/companies/${companyId}/transaction`, {
            method: 'POST',
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            let errorMsg = `Server error: ${response.status} ${response.statusText}`;
            try {
                const text = await response.text();
                if (text) {
                    const parsed = JSON.parse(text);
                    if (parsed.error) errorMsg = parsed.error;
                }
            } catch (_) {}
            throw new Error(errorMsg);
        }

        await this.getTransactions(true);
    }

    async fetchTransactions() {
        this.cache = [];
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) return;

        try {
            const headers = await this.companyManager.setAuthorizationHeaders({});
            const buffer = await fetchSignedUrlData(`/api/v1/companies/${companyId}/transactions`, { headers });
            const payload = new Uint8Array(buffer);

            const decoded = transactions.TransactionTableProto.decode(payload);
            this.cache = decoded.rows || [];
        } catch (error) {
            console.error("Failed to fetch transactions:", error);
            this.cache = [];
        }
    }
}


