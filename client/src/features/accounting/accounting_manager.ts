import { accounting, common } from "../../proto/compiled_proto.js";
import { fetchSignedUrlData } from "../../core/utils.js";
import { I18n } from "../../core/i18n.js";
import type { CompanyManager } from "../company/company_manager.js";
import type { TransactionDraft } from "./add_transaction/transaction_draft.js";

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

export class AccountingManager {
    private cache: accounting.IAccountingProto | null = null;
    public companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.cache = null;
        this.companyManager = companyManager;
    }

    public clearCache(): void {
        this.cache = null;
    }

    async getAccounting(forceRefresh: boolean = false): Promise<accounting.IAccountingProto> {
        if (this.cache !== null && !forceRefresh) {
            return this.cache;
        }
        return await this.fetchAccounting();
    }

    async getAccounts(forceRefresh: boolean = false): Promise<accounting.IAccountProto[]> {
        const accounting = await this.getAccounting(forceRefresh);
        return accounting.accounts || [];
    }

    async getChartOfAccounts(forceRefresh: boolean = false): Promise<accounting.IAccountProto[]> {
        return this.getAccounts(forceRefresh);
    }

    async getTransactions(forceRefresh: boolean = false): Promise<accounting.ITransactionRowProto[]> {
        const accounting = await this.getAccounting(forceRefresh);
        return accounting.transactions || [];
    }

    async getInitialBalance(forceRefresh: boolean = false): Promise<accounting.ITransactionRowProto | null> {
        const accounting = await this.getAccounting(forceRefresh);
        return accounting.initialBalance || null;
    }

    async getSettings(forceRefresh: boolean = false): Promise<accounting.IAccountingSettingsProto | null> {
        const accounting = await this.getAccounting(forceRefresh);
        return accounting.settings || null;
    }

    async isDateLocked(dateId: number): Promise<boolean> {
        const settings = await this.getSettings();
        if (!settings || !settings.lockedUntilDateId || settings.lockedUntilDateId <= 0) {
            return false;
        }
        return settings.lockedUntilDateId >= dateId;
    }

    async isCashBasisAccounting(): Promise<boolean> {
        const settings = await this.getSettings();
        return !!settings?.cashBasisAccounting;
    }

    async saveSettings(settings: accounting.IAccountingSettingsProto): Promise<accounting.IAccountingSettingsProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        const settingsMsg = accounting.AccountingSettingsProto.create(settings);
        const encoded = accounting.AccountingSettingsProto.encode(settingsMsg).finish();

        const response = await fetch(`/api/v1/companies/${companyId}/accounting/settings`, {
            method: 'PUT',
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
        return (await this.getSettings())!;
    }

    async createTransactions(drafts: TransactionDraft[]): Promise<accounting.ITransactionRowProto[]> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        const rowMsgs = drafts.map(draft => accounting.TransactionRowProto.create({
            dateId: draft.getDateId(),
            description: draft.description,
            columns: draft.toColumnsMap()
        }));

        const accountingMsg = accounting.AccountingProto.create({ transactions: rowMsgs });
        const encoded = accounting.AccountingProto.encode(accountingMsg).finish();

        const response = await fetch(`/api/v1/companies/${companyId}/transactions`, {
            method: 'POST',
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        const buffer = await response.arrayBuffer();
        const respMsg = accounting.AccountingProto.decode(new Uint8Array(buffer));

        await this.fetchAccounting();
        return respMsg.transactions || [];
    }

    async updateTransaction(transactionId: number, draft: TransactionDraft): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        const rowMsg = accounting.TransactionRowProto.create({
            transactionId,
            dateId: draft.getDateId(),
            description: draft.description,
            columns: draft.toColumnsMap()
        });

        const encoded = accounting.TransactionRowProto.encode(rowMsg).finish();

        const response = await fetch(`/api/v1/companies/${companyId}/transaction/${transactionId}`, {
            method: 'PUT',
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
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

        await this.fetchAccounting();
    }

    async saveInitialBalance(draft: TransactionDraft): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        const rowMsg = accounting.TransactionRowProto.create({
            transactionId: 0,
            dateId: 0,
            description: draft.description || "Ingående balans",
            columns: draft.toColumnsMap()
        });

        const encoded = accounting.TransactionRowProto.encode(rowMsg).finish();

        const response = await fetch(`/api/v1/companies/${companyId}/transaction/0`, {
            method: 'PUT',
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
    }

    async setAccount(account: accounting.IAccountProto): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        const msg = accounting.AccountProto.create(account);
        const encoded = accounting.AccountProto.encode(msg).finish();

        headers['Content-Type'] = 'application/x-protobuf';
        const response = await fetch(`/api/v1/companies/${companyId}/account/${account.number}`, {
            method: 'PUT',
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
    }

    async deleteAccount(accountNumber: number): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        const response = await fetch(`/api/v1/companies/${companyId}/account/${accountNumber}`, {
            method: 'DELETE',
            headers
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
    }

    async fetchAccounting(): Promise<accounting.IAccountingProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            this.cache = { accounts: [], transactions: [], initialBalance: null };
            return this.cache;
        }

        try {
            const headers = await this.companyManager.setAuthorizationHeaders({});
            const buffer = await fetchSignedUrlData(`/api/v1/companies/${companyId}/accounting`, { headers });
            const payload = new Uint8Array(buffer);
            this.cache = accounting.AccountingProto.decode(payload);
        } catch (error) {
            console.error("Failed to fetch accounting:", error);
            this.cache = { accounts: [], transactions: [], initialBalance: null };
        }

        return this.cache || { accounts: [], transactions: [], initialBalance: null };
    }
}

