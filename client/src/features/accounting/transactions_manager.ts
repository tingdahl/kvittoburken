import { transactions, common } from "../../proto/compiled_proto.js";
import { fetchSignedUrlData } from "../../core/utils.js";
import { I18n } from "../../core/i18n.js";
import type { CompanyManager } from "../company/company_manager.js";

async function parseResponseError(response: Response): Promise<string> {
    if (response.status === 422) {
        try {
            const buffer = await response.arrayBuffer();
            const apiError = common.ApiError.decode(new Uint8Array(buffer));
            if (apiError.errorKey) {
                return I18n.t(apiError.errorKey);
            }
            if (apiError.error) {
                return apiError.error;
            }
        } catch (_) {}
    }
    let errorMsg = `Server error: ${response.status} ${response.statusText}`;
    try {
        const text = await response.text();
        if (text) {
            const parsed = JSON.parse(text);
            if (parsed.error) errorMsg = parsed.error;
        }
    } catch (_) {}
    return errorMsg;
}

export class TransactionManager {
    private cache: transactions.ITransactionRowProto[] | null = null;
    private initialBalanceCache: transactions.ITransactionRowProto | null = null;
    public companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.cache = null;
        this.initialBalanceCache = null;
        this.companyManager = companyManager;
    }

    async getTransactions(forceRefresh: boolean = false): Promise<transactions.ITransactionRowProto[]> {
        if (this.cache !== null && !forceRefresh) {
            return this.cache;
        }

        await this.fetchTransactions();
        return this.cache || [];
    }

    async getInitialBalance(forceRefresh: boolean = false): Promise<transactions.ITransactionRowProto | null> {
        if (this.cache !== null && !forceRefresh) {
            return this.initialBalanceCache;
        }

        await this.fetchTransactions();
        return this.initialBalanceCache;
    }

    async createTransactions(drafts: import("./add_transaction/transaction_draft.js").TransactionDraft[]): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        const rows = drafts.map(draft => transactions.TransactionRowProto.create({
            dateId: draft.getDateId(),
            description: draft.description,
            columns: draft.toColumnsMap()
        }));

        const tableMsg = transactions.TransactionTableProto.create({ rows });
        const encoded = transactions.TransactionTableProto.encode(tableMsg).finish();

        const response = await fetch(`/api/v1/companies/${companyId}/transactions`, {
            method: 'POST',
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchTransactions();
    }


    async updateTransaction(transactionId: number, draft: import("./add_transaction/transaction_draft.js").TransactionDraft): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        const rowMsg = transactions.TransactionRowProto.create({
            transactionId,
            dateId: draft.getDateId(),
            description: draft.description,
            columns: draft.toColumnsMap()
        });

        const encoded = transactions.TransactionRowProto.encode(rowMsg).finish();

        const response = await fetch(`/api/v1/companies/${companyId}/transaction/${transactionId}`, {
            method: 'PUT',
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchTransactions();
    }

    async deleteTransaction(transactionId: number): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});

        const response = await fetch(`/api/v1/companies/${companyId}/transaction/${transactionId}`, {
            method: 'DELETE',
            headers
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchTransactions();
    }

    async saveInitialBalance(draft: import("./add_transaction/transaction_draft.js").TransactionDraft): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        const rowMsg = transactions.TransactionRowProto.create({
            transactionId: 0,
            dateId: 0,
            description: draft.description || "Ingående balans",
            columns: draft.toColumnsMap()
        });

        const encoded = transactions.TransactionRowProto.encode(rowMsg).finish();

        const response = await fetch(`/api/v1/companies/${companyId}/transaction/0`, {
            method: 'PUT',
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchTransactions();
    }

    async fetchTransactions() {
        this.cache = [];
        this.initialBalanceCache = null;
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) return;

        try {
            const headers = await this.companyManager.setAuthorizationHeaders({});
            const buffer = await fetchSignedUrlData(`/api/v1/companies/${companyId}/transactions`, { headers });
            const payload = new Uint8Array(buffer);

            const decoded = transactions.TransactionTableProto.decode(payload);
            this.cache = decoded.rows || [];
            this.initialBalanceCache = decoded.initialBalance || null;
        } catch (error) {
            console.error("Failed to fetch transactions:", error);
            this.cache = [];
            this.initialBalanceCache = null;
        }
    }
}



