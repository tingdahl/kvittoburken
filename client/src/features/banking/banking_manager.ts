import { banking, common } from "../../proto/compiled_proto.js";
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

export class BankingManager {
    private cache: banking.IBankingProto | null = null;
    public companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.cache = null;
        this.companyManager = companyManager;
    }

    public clearCache(): void {
        this.cache = null;
    }

    async getBanking(forceRefresh: boolean = false): Promise<banking.IBankingProto> {
        if (this.cache !== null && !forceRefresh) {
            return this.cache;
        }
        return await this.fetchBanking();
    }

    async getAccounts(forceRefresh: boolean = false): Promise<banking.IBankAccountProto[]> {
        const bankingData = await this.getBanking(forceRefresh);
        return bankingData.accounts || [];
    }

    async createAccount(accountData: banking.ICreateBankAccountRequestProto): Promise<banking.IBankAccountProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        // Ensure currency matches company currency
        const reqData: banking.ICreateBankAccountRequestProto = {
            ...accountData,
            currency: accountData.currency || this.companyManager.getCurrency(),
        };

        const msg = banking.CreateBankAccountRequestProto.create(reqData);
        const encoded = banking.CreateBankAccountRequestProto.encode(msg).finish();
        const bodyBuffer = encoded.buffer.slice(encoded.byteOffset, encoded.byteOffset + encoded.byteLength) as ArrayBuffer;

        const response = await fetch(`/api/v1/companies/${companyId}/banking/accounts`, {
            method: 'POST',
            headers,
            body: bodyBuffer,
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        const buffer = await response.arrayBuffer();
        const createdAccount = banking.BankAccountProto.decode(new Uint8Array(buffer));

        await this.fetchBanking();
        return createdAccount;
    }

    async updateAccount(accountId: number, accountData: banking.IUpdateBankAccountRequestProto): Promise<banking.IBankAccountProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers['Content-Type'] = 'application/x-protobuf';

        // Ensure currency matches company currency
        const reqData: banking.IUpdateBankAccountRequestProto = {
            ...accountData,
            currency: accountData.currency || this.companyManager.getCurrency(),
        };

        const msg = banking.UpdateBankAccountRequestProto.create(reqData);
        const encoded = banking.UpdateBankAccountRequestProto.encode(msg).finish();
        const bodyBuffer = encoded.buffer.slice(encoded.byteOffset, encoded.byteOffset + encoded.byteLength) as ArrayBuffer;

        const response = await fetch(`/api/v1/companies/${companyId}/banking/accounts/${accountId}`, {
            method: 'PUT',
            headers,
            body: bodyBuffer,
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        const buffer = await response.arrayBuffer();
        const updatedAccount = banking.BankAccountProto.decode(new Uint8Array(buffer));

        await this.fetchBanking();
        return updatedAccount;
    }

    async deleteAccount(accountId: number): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});

        const response = await fetch(`/api/v1/companies/${companyId}/banking/accounts/${accountId}`, {
            method: 'DELETE',
            headers,
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchBanking();
    }

    async fetchBanking(): Promise<banking.IBankingProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            this.cache = { accounts: [] };
            return this.cache;
        }

        try {
            const headers = await this.companyManager.setAuthorizationHeaders({});
            const buffer = await fetchSignedUrlData(`/api/v1/companies/${companyId}/banking`, { headers });
            const payload = new Uint8Array(buffer);
            this.cache = banking.BankingProto.decode(payload);
        } catch (error) {
            console.error("Failed to fetch banking catalog:", error);
            this.cache = { accounts: [] };
        }

        return this.cache || { accounts: [] };
    }
}
