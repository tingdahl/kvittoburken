import { accounting, common, companies } from "../../proto/compiled_proto.js";
import { BAS_KONTOPLAN, getBASKontoplan } from "./bas_kontoplan.js";
import { fetchSignedUrlData } from "../../core/utils.js";
import { I18n } from "../../core/i18n.js";
import {
    CacheSync,
    CACHE_DOMAIN_ACCOUNTING,
    CACHE_DOMAIN_ALL,
    CACHE_ENTITY_TRANSACTION,
} from "../../core/cache_sync.js";
import {
    HEADER_CONTENT_TYPE,
    CONTENT_TYPE_PROTOBUF,
    HTTP_METHOD_POST,
    HTTP_METHOD_PUT,
    HTTP_METHOD_DELETE,
    HTTP_STATUS_UNPROCESSABLE_ENTITY,
    ERROR_NO_COMPANY_SELECTED,
    getCompanyApiPath,
} from "../../core/common.js";
import type { CompanyManager } from "../company/company_manager.js";
import type { TransactionDraft } from "./add_transaction/transaction_draft.js";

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

export class AccountingManager {
    private cache: accounting.IAccountingProto | null = null;
    public companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.cache = null;
        this.companyManager = companyManager;

        CacheSync.onInvalidate((payload) => {
            if ((payload.domain === CACHE_DOMAIN_ACCOUNTING || payload.domain === CACHE_DOMAIN_ALL) &&
                (!payload.companyId || String(payload.companyId) === String(this.companyManager.getCompanyId()))) {
                this.clearCache();
            }
        });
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
        const accountingData = await this.getAccounting(forceRefresh);
        const companyDetails = this.companyManager?.getCompanyDetails ? this.companyManager.getCompanyDetails() : null;
        const isIncorporated = companyDetails ? companyDetails.companyType === companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_INCORPORATED : true;

        const defaultTemplates = getBASKontoplan(isIncorporated);
        const overrides = accountingData.accounts || [];

        const overrideMap = new Map<number, accounting.IAccountProto>();
        for (const override of overrides) {
            if (override.number) {
                overrideMap.set(override.number, override);
            }
        }

        const merged: accounting.IAccountProto[] = [];
        const seenNumbers = new Set<number>();

        for (const def of defaultTemplates) {
            seenNumbers.add(def.number);
            const override = overrideMap.get(def.number);

            if (!override) {
                merged.push({
                    number: def.number,
                    name: def.name,
                    description: def.description,
                    disabled: false,
                    standardAccount: true,
                });
            } else {
                // Field-level substitution: use override text if non-empty, otherwise default text
                const name = (override.name && override.name.trim() !== '') ? override.name : def.name;
                const description = (override.description && override.description.trim() !== '') ? override.description : def.description;
                merged.push({
                    number: def.number,
                    name: name,
                    description: description,
                    disabled: override.disabled === true,
                    standardAccount: true,
                    createdAtUnixMs: override.createdAtUnixMs,
                    updatedAtUnixMs: override.updatedAtUnixMs,
                    createdBy: override.createdBy,
                    modifiedBy: override.modifiedBy,
                });
            }
        }

        // Include custom or cross-type accounts (falling back to full BAS_KONTOPLAN for empty names)
        const allBasMap = new Map(BAS_KONTOPLAN.map(acc => [acc.number, acc]));
        for (const override of overrides) {
            if (override.number && !seenNumbers.has(override.number)) {
                const fallbackBas = allBasMap.get(override.number);
                const name = (override.name && override.name.trim() !== '') ? override.name : (fallbackBas?.name || '');
                const description = (override.description && override.description.trim() !== '') ? override.description : (fallbackBas?.description || '');
                merged.push({
                    ...override,
                    name,
                    description,
                    standardAccount: Boolean(fallbackBas),
                });
            }
        }

        merged.sort((a, b) => (a.number || 0) - (b.number || 0));
        return merged;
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
            throw new Error(ERROR_NO_COMPANY_SELECTED);
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;

        const settingsMsg = accounting.AccountingSettingsProto.create(settings);
        const encoded = accounting.AccountingSettingsProto.encode(settingsMsg).finish();

        const response = await fetch(getCompanyApiPath(companyId, 'accounting/settings'), {
            method: HTTP_METHOD_PUT,
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, companyId);
        return (await this.getSettings())!;
    }

    async createTransactions(drafts: TransactionDraft[]): Promise<accounting.ITransactionRowProto[]> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error(ERROR_NO_COMPANY_SELECTED);
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;

        const rowMsgs = drafts.map(draft => accounting.TransactionRowProto.create({
            dateId: draft.getDateId(),
            description: draft.description,
            columns: draft.toColumnsMap()
        }));

        const accountingMsg = accounting.AccountingProto.create({ transactions: rowMsgs });
        const encoded = accounting.AccountingProto.encode(accountingMsg).finish();

        const response = await fetch(getCompanyApiPath(companyId, 'transactions'), {
            method: HTTP_METHOD_POST,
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
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, companyId);
        return respMsg.transactions || [];
    }

    async updateTransaction(transactionId: number, draft: TransactionDraft): Promise<accounting.ITransactionRowProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error(ERROR_NO_COMPANY_SELECTED);
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;

        const rowMsg = accounting.TransactionRowProto.create({
            transactionId,
            dateId: draft.getDateId(),
            description: draft.description,
            columns: draft.toColumnsMap()
        });

        const encoded = accounting.TransactionRowProto.encode(rowMsg).finish();

        const response = await fetch(getCompanyApiPath(companyId, `transaction/${transactionId}`), {
            method: HTTP_METHOD_PUT,
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        const buffer = await response.arrayBuffer();
        const updatedRow = accounting.TransactionRowProto.decode(new Uint8Array(buffer));

        await this.fetchAccounting();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, companyId, { entityType: CACHE_ENTITY_TRANSACTION, entityId: transactionId });
        return updatedRow;
    }

    async deleteTransaction(transactionId: number): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error(ERROR_NO_COMPANY_SELECTED);
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});

        const response = await fetch(getCompanyApiPath(companyId, `transaction/${transactionId}`), {
            method: HTTP_METHOD_DELETE,
            headers
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, companyId, { entityType: CACHE_ENTITY_TRANSACTION, entityId: transactionId });
    }

    async saveInitialBalance(draft: TransactionDraft): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error(ERROR_NO_COMPANY_SELECTED);
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;

        const rowMsg = accounting.TransactionRowProto.create({
            transactionId: 0,
            dateId: 0,
            description: draft.description || "Ingående balans",
            columns: draft.toColumnsMap()
        });

        const encoded = accounting.TransactionRowProto.encode(rowMsg).finish();

        const response = await fetch(getCompanyApiPath(companyId, 'transaction/0'), {
            method: HTTP_METHOD_PUT,
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, companyId);
    }

    async setAccount(account: accounting.IAccountProto): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error(ERROR_NO_COMPANY_SELECTED);
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        const msg = accounting.AccountProto.create(account);
        const encoded = accounting.AccountProto.encode(msg).finish();

        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;
        const response = await fetch(getCompanyApiPath(companyId, `account/${account.number}`), {
            method: HTTP_METHOD_PUT,
            headers,
            body: encoded.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, companyId);
    }

    async deleteAccount(accountNumber: number): Promise<void> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error(ERROR_NO_COMPANY_SELECTED);
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        const response = await fetch(getCompanyApiPath(companyId, `account/${accountNumber}`), {
            method: HTTP_METHOD_DELETE,
            headers
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        await this.fetchAccounting();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, companyId);
    }

    async importAccounting(
        payload: accounting.IAccountingProto,
        options: { mode: 'replace_period' | 'append' | 'replace_all'; startDate?: number; endDate?: number }
    ): Promise<{ created_count: number; replaced_count: number; accounts_added: number }> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            throw new Error(ERROR_NO_COMPANY_SELECTED);
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;

        const msg = accounting.AccountingProto.create(payload);
        const encoded = accounting.AccountingProto.encode(msg).finish();

        const params = new URLSearchParams({ mode: options.mode });
        if (options.startDate && options.startDate > 0) {
            params.set('start_date', String(options.startDate));
        }
        if (options.endDate && options.endDate > 0) {
            params.set('end_date', String(options.endDate));
        }

        const response = await fetch(`${getCompanyApiPath(companyId, 'accounting/import')}?${params.toString()}`, {
            method: HTTP_METHOD_POST,
            headers,
            body: encoded.slice().buffer as ArrayBuffer,
        });

        if (!response.ok) {
            const errorMsg = await parseResponseError(response);
            throw new Error(errorMsg);
        }

        const result = await response.json();
        await this.fetchAccounting();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, companyId);
        return result;
    }

    async fetchAccounting(): Promise<accounting.IAccountingProto> {
        const companyId = this.companyManager.getCompanyId();
        if (!companyId) {
            this.cache = { accounts: [], transactions: [], initialBalance: null };
            return this.cache;
        }

        try {
            const headers = await this.companyManager.setAuthorizationHeaders({});
            const buffer = await fetchSignedUrlData(getCompanyApiPath(companyId, 'accounting'), { headers });
            const payload = new Uint8Array(buffer);
            this.cache = accounting.AccountingProto.decode(payload);
        } catch (error) {
            console.error("Failed to fetch accounting:", error);
            this.cache = { accounts: [], transactions: [], initialBalance: null };
        }

        return this.cache || { accounts: [], transactions: [], initialBalance: null };
    }
}

