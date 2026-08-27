import { banking, common } from "../../proto/compiled_proto.js";
import { fetchSignedUrlData } from "../../core/utils.js";
import { I18n } from "../../core/i18n.js";
import { CacheSync, CACHE_DOMAIN_BANKING, CACHE_DOMAIN_ALL } from "../../core/cache_sync.js";
import {
    HEADER_CONTENT_TYPE,
    CONTENT_TYPE_PROTOBUF,
    HTTP_METHOD_POST,
    HTTP_METHOD_PUT,
    HTTP_METHOD_DELETE,
    HTTP_STATUS_UNPROCESSABLE_ENTITY,
    getCompanyApiPath,
} from "../../core/common.js";
import type { CompanyManager } from "../company/company_manager.js";

async function parseResponseError(response: Response): Promise<string> {
    if (response.status === HTTP_STATUS_UNPROCESSABLE_ENTITY) {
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

export interface UnassociatedBankTransaction {
    accountId: number;
    accountName: string;
    bankName: string;
    transaction: banking.IBankTransactionProto;
}

export class BankingManager {
    private cache: banking.IBankingProto | null = null;
    public companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.cache = null;
        this.companyManager = companyManager;

        CacheSync.onInvalidate((payload) => {
            if ((payload.domain === CACHE_DOMAIN_BANKING || payload.domain === CACHE_DOMAIN_ALL) &&
                (!payload.companyId || String(payload.companyId) === String(this.companyManager.getCompanyId()))) {
                this.clearCache();
            }
        });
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

    async getUnassociatedTransactions(forceRefresh: boolean = false): Promise<UnassociatedBankTransaction[]> {
        const bankingData = await this.getBanking(forceRefresh);
        const result: UnassociatedBankTransaction[] = [];

        if (bankingData.accounts) {
            for (const account of bankingData.accounts) {
                if (account.transactions && account.accountId != null) {
                    for (const tx of account.transactions) {
                        if (!tx.transactionIds || tx.transactionIds.length === 0) {
                            result.push({
                                accountId: account.accountId,
                                accountName: account.accountName || '',
                                bankName: account.bankName || '',
                                transaction: tx,
                            });
                        }
                    }
                }
            }
        }

        // Sort descending by date (newest first)
        result.sort((a, b) => (b.transaction.dateId || 0) - (a.transaction.dateId || 0));
        return result;
    }

    async createAccount(accountData: banking.ICreateBankAccountRequestProto): Promise<banking.IBankAccountProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;

        // Ensure currency matches company currency
        const reqData: banking.ICreateBankAccountRequestProto = {
            ...accountData,
            currency: accountData.currency || this.companyManager.getCurrency(),
        };

        const msg = banking.CreateBankAccountRequestProto.create(reqData);
        const encoded = banking.CreateBankAccountRequestProto.encode(msg).finish();
        const bodyBuffer = encoded.buffer.slice(encoded.byteOffset, encoded.byteOffset + encoded.byteLength) as ArrayBuffer;

        const response = await fetch(getCompanyApiPath(companyId, 'banking/accounts'), {
            method: HTTP_METHOD_POST,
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
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_BANKING, companyId);
        return createdAccount;
    }

    async updateAccount(accountId: number, accountData: banking.IUpdateBankAccountRequestProto): Promise<banking.IBankAccountProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;

        // Ensure currency matches company currency
        const reqData: banking.IUpdateBankAccountRequestProto = {
            ...accountData,
            currency: accountData.currency || this.companyManager.getCurrency(),
        };

        const msg = banking.UpdateBankAccountRequestProto.create(reqData);
        const encoded = banking.UpdateBankAccountRequestProto.encode(msg).finish();
        const bodyBuffer = encoded.buffer.slice(encoded.byteOffset, encoded.byteOffset + encoded.byteLength) as ArrayBuffer;

        const response = await fetch(getCompanyApiPath(companyId, `banking/accounts/${accountId}`), {
            method: HTTP_METHOD_PUT,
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
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_BANKING, companyId);
        return updatedAccount;
    }

    async deleteAccount(accountId: number): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});

        const response = await fetch(getCompanyApiPath(companyId, `banking/accounts/${accountId}`), {
            method: HTTP_METHOD_DELETE,
            headers,
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchBanking();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_BANKING, companyId);
    }

    async addTransactions(accountId: number, transactions: banking.IBankTransactionProto[]): Promise<banking.IBankTransactionProto[]> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;

        const msg = banking.AddBankTransactionsRequestProto.create({ transactions });
        const encoded = banking.AddBankTransactionsRequestProto.encode(msg).finish();
        const bodyBuffer = encoded.buffer.slice(encoded.byteOffset, encoded.byteOffset + encoded.byteLength) as ArrayBuffer;

        const response = await fetch(getCompanyApiPath(companyId, `banking/accounts/${accountId}/transactions`), {
            method: HTTP_METHOD_POST,
            headers,
            body: bodyBuffer,
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        const buffer = await response.arrayBuffer();
        const respMsg = banking.AddBankTransactionsRequestProto.decode(new Uint8Array(buffer));

        await this.fetchBanking();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_BANKING, companyId);
        return respMsg.transactions || [];
    }

    async deleteBankTransaction(accountId: number, transactionId: number): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});

        const response = await fetch(getCompanyApiPath(companyId, `banking/accounts/${accountId}/transactions/${transactionId}`), {
            method: HTTP_METHOD_DELETE,
            headers,
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchBanking();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_BANKING, companyId);
    }

    async fetchBanking(): Promise<banking.IBankingProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            this.cache = { accounts: [] };
            return this.cache;
        }

        try {
            const headers = await this.companyManager.setAuthorizationHeaders({});
            const buffer = await fetchSignedUrlData(getCompanyApiPath(companyId, 'banking'), { headers });
            const payload = new Uint8Array(buffer);
            this.cache = banking.BankingProto.decode(payload);
        } catch (error) {
            console.error("Failed to fetch banking catalog:", error);
            this.cache = { accounts: [] };
        }

        return this.cache || { accounts: [] };
    }
}
