import { companies, common } from "../../proto/compiled_proto.js";
import { I18n } from "../../core/i18n.js";
import { CacheSync, CACHE_DOMAIN_COMPANIES, CACHE_DOMAIN_USERS, CACHE_DOMAIN_ACCOUNTING, CACHE_DOMAIN_ALL } from "../../core/cache_sync.js";
import {
    HEADER_CONTENT_TYPE,
    HEADER_AUTHORIZATION,
    CONTENT_TYPE_PROTOBUF,
    HTTP_METHOD_POST,
    HTTP_METHOD_PUT,
    HTTP_METHOD_DELETE,
    HTTP_STATUS_UNPROCESSABLE_ENTITY,
    API_COMPANIES_PATH,
    getCompanyApiPath,
    getAuthBearerString,
} from "../../core/common.js";
import { AccountingManager } from "../accounting/accounting_manager.js";
import { FilesManager } from "../files/files_manager.js";
import { BankingManager } from "../banking/banking_manager.js";
import { unzipEntries } from "@tingdahl/tsutils/zip";
import { uploadToSignedUrl } from "../../core/utils.js";

const LAST_COMPANY_ID_KEY = 'kvittoburken_last_company_id';

/**
 * Returns true if the company is marked for deletion (deleteOnDateid > 0).
 */
export function isCompanyDeleted(company: companies.ICompanyProtoRow | null | undefined): boolean {
    return Boolean(company?.deleteOnDateid && Number(company.deleteOnDateid) !== 0);
}

export class CompanyManager {
    public readonly companySummaryPanelId = 'company-summary-panel';
    public readonly settingsPanelId = 'company-settings-panel';
    public readonly selectCompanyPanelId = 'select-company-panel';
    public getToken: () => Promise<string | null>;
    private cachedCompanies: companies.ICompanyProtoRow[] | null = null;
    private onCompanyChangedCallback: (companyId: string, targetPanelId?: string) => void;
    private companyDetails: companies.ICompanyProtoRow | null = null;
    private accountingManager: AccountingManager | null = null;
    private filesManager: FilesManager | null = null;
    private bankingManager: BankingManager | null = null;

    constructor(
        getToken: () => Promise<string | null>,
        onCompanySelected: (companyId: string, targetPanelId?: string) => void
    ) {
        this.getToken = getToken;
        this.onCompanyChangedCallback = onCompanySelected;

        CacheSync.onInvalidate((payload) => {
            if (payload.domain === CACHE_DOMAIN_COMPANIES || payload.domain === CACHE_DOMAIN_ALL) {
                this.cachedCompanies = null;
            }
        });
    }

    public clearSelection(): void {
        this.companyDetails = null;
        this.cachedCompanies = null;
        this.accountingManager = null;
        this.filesManager = null;
        this.bankingManager = null;
        try {
            localStorage.removeItem(LAST_COMPANY_ID_KEY);
        } catch { }
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_ALL);
    }

    public selectCompany(companyId: string | number | any, targetPanelId?: string): void {
        const compIdStr = String(companyId);
        this.companyDetails = this.cachedCompanies?.find(company => String(company.id) === compIdStr) || null;
        this.accountingManager = null;
        this.filesManager = null;
        this.bankingManager = null;
        try {
            localStorage.setItem(LAST_COMPANY_ID_KEY, compIdStr);
        } catch { }
        this.onCompanyChangedCallback(compIdStr, targetPanelId);
    }

    async deleteCompany(companyId: string | number | any): Promise<void> {
        const compIdStr = String(companyId);
        const headers = await this.setAuthorizationHeaders({});

        const response = await fetch(getCompanyApiPath(compIdStr), {
            method: HTTP_METHOD_DELETE,
            headers,
        });

        if (!response.ok) {
            throw new Error(I18n.t('ERROR_DELETE_FAILED'));
        }

        if (String(this.companyDetails?.id) === compIdStr) {
            this.companyDetails = null;
            try {
                localStorage.removeItem(LAST_COMPANY_ID_KEY);
            } catch { }
        }

        this.cachedCompanies = await this.fetchCompaniesFromApi();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_COMPANIES);
    }

    async undeleteCompany(companyId: string | number | any): Promise<void> {
        const compIdStr = String(companyId);
        const headers = await this.setAuthorizationHeaders({});

        const response = await fetch(getCompanyApiPath(compIdStr, 'undelete'), {
            method: HTTP_METHOD_POST,
            headers,
        });

        if (!response.ok) {
            throw new Error(I18n.t('ERROR_UNDELETE_FAILED') || 'Kunde inte återställa företaget');
        }

        this.cachedCompanies = await this.fetchCompaniesFromApi();
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_COMPANIES);
    }

    public getAccountingManager(): AccountingManager {
        if (!this.accountingManager) {
            this.accountingManager = new AccountingManager(this);
        }
        return this.accountingManager;
    }

    public getFilesManager(): FilesManager {
        if (!this.filesManager) {
            this.filesManager = new FilesManager(this);
        }
        return this.filesManager;
    }

    public getBankingManager(): BankingManager {
        if (!this.bankingManager) {
            this.bankingManager = new BankingManager(this);
        }
        return this.bankingManager;
    }

    public getCurrency(): string {
        return this.companyDetails?.currency || 'SEK';
    }

    public initSavedCompany(): boolean {
        if (!this.cachedCompanies || this.cachedCompanies.length === 0) {
            return false;
        }
        let savedId: string | null = null;
        try {
            savedId = localStorage.getItem(LAST_COMPANY_ID_KEY);
        } catch { }

        const activeCompanies = this.cachedCompanies.filter(c => !isCompanyDeleted(c));
        const foundSaved = savedId ? activeCompanies.find(company => String(company.id) === savedId) : null;
        const selectedCompany = foundSaved || activeCompanies[0];
        if (selectedCompany?.id != null) {
            this.selectCompany(selectedCompany.id);
            return true;
        }
        return false;
    }

    async getCompanies(forceRefresh: boolean = false): Promise<companies.ICompanyProtoRow[]> {
        if (!this.cachedCompanies || forceRefresh) {
            this.cachedCompanies = await this.fetchCompaniesFromApi();

            if (this.companyDetails?.id != null) {
                const updated = this.cachedCompanies.find(c => String(c.id) === String(this.companyDetails?.id));
                if (updated) {
                    this.companyDetails = updated;
                }
            }
        }
        return this.cachedCompanies || [];
    }


    async createNewCompany(companyName: string, companyType: companies.CompanyProtoRow.CompanyType): Promise<void> {
        const headers = await this.setAuthorizationHeaders({});

        const msg = companies.CompanyProtoRow.create({ name: companyName, companyType: companyType });
        const encoded = companies.CompanyProtoRow.encode(msg).finish();

        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;
        const response = await fetch(API_COMPANIES_PATH, {
            method: HTTP_METHOD_POST,
            headers,
            body: encoded.slice().buffer as ArrayBuffer,
        });
        if (!response.ok) {
            throw new Error(`Failed to create company: ${response.statusText}`);
        }

        let createdId: string | null = null;
        try {
            const resJson = await response.json();
            if (resJson?.id != null) {
                createdId = String(resJson.id);
            }
        } catch {
            // Ignore JSON decode errors
        }

        this.cachedCompanies = await this.fetchCompaniesFromApi();
        if (createdId) {
            this.selectCompany(createdId, this.settingsPanelId);
        } else {
            const company = this.cachedCompanies?.find(company => company.name === companyName);
            if (company?.id != null) {
                this.selectCompany(company.id, this.settingsPanelId);
            }
        }
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_COMPANIES);
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_USERS);
    }

    async importCompanyZip(file: File, onProgress?: (stepText: string, percent: number) => void): Promise<string> {
        onProgress?.(I18n.t('IMPORT_STEP_UNZIPPING', undefined, 'Läser in ZIP-arkiv...'), 10);
        const arrayBuffer = await file.arrayBuffer();
        const entries = await unzipEntries(new Uint8Array(arrayBuffer));
        if (entries.size === 0) {
            throw new Error(I18n.t('ERROR_INVALID_ZIP_ARCHIVE', undefined, 'Ogiltigt eller tomt ZIP-arkiv'));
        }

        let companyBytes: Uint8Array | null = null;
        let accountingBytes: Uint8Array | null = null;
        let bankingBytes: Uint8Array | null = null;
        let filesBytes: Uint8Array | null = null;
        const rawFilesToUpload = new Map<string, Uint8Array>();

        for (const [key, data] of entries.entries()) {
            let norm = key.replace(/^\.\//, '').replace(/^\//, '');
            if (norm.startsWith('companies/')) {
                const parts = norm.split('/');
                if (parts.length > 2) {
                    norm = parts.slice(2).join('/');
                } else if (parts.length === 2) {
                    norm = parts[1];
                }
            }

            if (norm === 'company.v1.pb.zst' || norm.endsWith('/company.v1.pb.zst')) {
                companyBytes = data;
            } else if (norm === 'accounting.v1.pb.zst' || norm.endsWith('/accounting.v1.pb.zst')) {
                accountingBytes = data;
            } else if (norm === 'banking.v1.pb.zst' || norm.endsWith('/banking.v1.pb.zst')) {
                bankingBytes = data;
            } else if (norm === 'files.v1.pb.zst' || norm.endsWith('/files.v1.pb.zst')) {
                filesBytes = data;
            } else if (norm.startsWith('files/') || norm.startsWith('audit/')) {
                rawFilesToUpload.set(norm, data);
            }
        }

        if (!companyBytes) {
            throw new Error(I18n.t('ERROR_MISSING_COMPANY_DATA', undefined, 'Säkerhetskopian saknar företagsdata (company.v1.pb.zst)'));
        }

        const uint8ToBase64 = (bytes: Uint8Array): string => {
            let binary = '';
            const len = bytes.byteLength;
            for (let i = 0; i < len; i++) {
                binary += String.fromCharCode(bytes[i]);
            }
            return btoa(binary);
        };

        onProgress?.(I18n.t('IMPORT_STEP_CREATING', undefined, 'Skapar företag och läser in bokföringsdata...'), 30);

        const payload = {
            company_data: uint8ToBase64(companyBytes),
            accounting_data: accountingBytes ? uint8ToBase64(accountingBytes) : '',
            banking_data: bankingBytes ? uint8ToBase64(bankingBytes) : '',
            files_catalog_data: filesBytes ? uint8ToBase64(filesBytes) : '',
            file_keys: Array.from(rawFilesToUpload.keys())
        };

        const headers = await this.setAuthorizationHeaders({});
        headers[HEADER_CONTENT_TYPE] = 'application/json';

        let response: Response;
        try {
            response = await fetch(`${API_COMPANIES_PATH}/import`, {
                method: HTTP_METHOD_POST,
                headers,
                body: JSON.stringify(payload),
            });
        } catch (e) {
            throw new Error(I18n.t('ERROR_IMPORT_NETWORK', undefined, 'Nätverksfel vid import av företag'));
        }

        if (!response.ok) {
            const errText = await response.text();
            throw new Error(errText || I18n.t('ERROR_IMPORT_FAILED', undefined, 'Kunde inte importera företaget'));
        }

        const resJson = await response.json();
        const newCompanyId = String(resJson.id);
        const signedUploadUrls: Record<string, string> = resJson.signed_upload_urls || {};

        const uploadKeys = Object.keys(signedUploadUrls);
        const totalFiles = uploadKeys.length;
        if (totalFiles > 0) {
            let uploaded = 0;
            const poolLimit = 6;
            const queue = [...uploadKeys];

            const worker = async () => {
                while (queue.length > 0) {
                    const key = queue.shift();
                    if (!key) break;
                    const url = signedUploadUrls[key];
                    const blobData = rawFilesToUpload.get(key);
                    if (url && blobData) {
                        try {
                            const lowerKey = key.toLowerCase();
                            const contentType =
                                lowerKey.endsWith('.pb.zst') || lowerKey.endsWith('.pb')
                                    ? CONTENT_TYPE_PROTOBUF
                                    : lowerKey.endsWith('.json')
                                        ? 'application/json'
                                        : 'application/octet-stream';
                            await uploadToSignedUrl(url, blobData, contentType);
                        } catch (err) {
                            console.warn(`Failed to upload imported file ${key}:`, err);
                        }
                    }
                    uploaded++;
                    const percent = 30 + Math.round((uploaded / totalFiles) * 65);
                    onProgress?.(
                        I18n.t('IMPORT_STEP_UPLOADING_FILES', { current: String(uploaded), total: String(totalFiles) }, `Laddar upp underlag (${uploaded}/${totalFiles})...`),
                        percent
                    );
                }
            };

            const workers = Array.from({ length: Math.min(poolLimit, totalFiles) }, () => worker());
            await Promise.all(workers);
        }

        onProgress?.(I18n.t('IMPORT_STEP_FINALIZING', undefined, 'Slutför import...'), 100);

        this.cachedCompanies = await this.fetchCompaniesFromApi();
        this.selectCompany(newCompanyId, this.settingsPanelId);
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_COMPANIES);
        CacheSync.broadcastInvalidation(CACHE_DOMAIN_USERS);

        return newCompanyId;
    }

    async updateCompany(companyName: string, legalId: string, vatId: string, companyType?: companies.CompanyProtoRow.CompanyType): Promise<void> {
        const companyId = this.companyDetails?.id;
        if (companyId == null) {
            throw new Error(I18n.t('ERROR_SAVE_FAILED'));
        }

        const compIdStr = String(companyId);
        const resolvedType = companyType ?? this.companyDetails?.companyType ?? companies.CompanyProtoRow.CompanyType.COMPANY_TYPE_PRIVATE;
        const typeChanged = this.companyDetails?.companyType !== resolvedType;
        const headers = await this.setAuthorizationHeaders({});

        const msg = companies.CompanyProtoRow.create({
            id: companyId,
            name: companyName,
            legalId,
            vatId,
            companyType: resolvedType,
        });
        const encoded = companies.CompanyProtoRow.encode(msg).finish();

        headers[HEADER_CONTENT_TYPE] = CONTENT_TYPE_PROTOBUF;

        let response: Response;
        try {
            response = await fetch(getCompanyApiPath(compIdStr), {
                method: HTTP_METHOD_PUT,
                headers,
                body: encoded.slice().buffer as ArrayBuffer,
            });
        } catch (e) {
            throw new Error(I18n.t('ERROR_SAVE_NETWORK'));
        }

        if (response.status === HTTP_STATUS_UNPROCESSABLE_ENTITY) {
            try {
                const buffer = await response.arrayBuffer();
                const apiError = common.ApiError.decode(new Uint8Array(buffer));
                throw new Error(I18n.t(apiError.errorKey));
            } catch (e) {
                if (e instanceof Error && e.message !== 'Failed to decode validation error') {
                    throw e;
                }
                throw new Error(I18n.t('ERROR_SAVE_FAILED'));
            }
        }

        if (!response.ok) {
            throw new Error(I18n.t('ERROR_SAVE_FAILED'));
        }

        try {
            const buffer = await response.arrayBuffer();
            const updated = companies.CompanyProtoRow.decode(new Uint8Array(buffer));
            this.companyDetails = updated;

            if (this.cachedCompanies) {
                const idx = this.cachedCompanies.findIndex(c => String(c.id) === compIdStr);
                if (idx >= 0) {
                    this.cachedCompanies[idx] = updated;
                }
            }
        } catch (e) {
            this.cachedCompanies = await this.fetchCompaniesFromApi();
        }

        CacheSync.broadcastInvalidation(CACHE_DOMAIN_COMPANIES);
        if (typeChanged) {
            CacheSync.broadcastInvalidation(CACHE_DOMAIN_ACCOUNTING, compIdStr);
        }
        this.onCompanyChangedCallback(compIdStr);
    }

    getCompanyDetails(): companies.ICompanyProtoRow | null {
        return this.companyDetails;
    }

    getCompanyId(): string | null {
        return this.companyDetails?.id != null ? String(this.companyDetails.id) : null;
    }

    private async fetchCompaniesFromApi(): Promise<companies.ICompanyProtoRow[]> {
        const headers = await this.setAuthorizationHeaders({});

        const response = await fetch(API_COMPANIES_PATH, { headers });
        if (!response.ok) {
            throw new Error(`Failed to fetch companies: ${response.statusText}`);
        }
        const buffer = await response.arrayBuffer();
        const payload = new Uint8Array(buffer);

        const decoded = companies.CompaniesProto.decode(payload);
        return decoded.companies || [];
    }

    async setAuthorizationHeaders(headers: Record<string, string>): Promise<Record<string, string>> {
        const token = await this.getToken();
        if (token) {
            headers[HEADER_AUTHORIZATION] = getAuthBearerString(token);
        }
        return headers;
    }

    async getAuditLogs(limit: number = 200): Promise<AuditEntry[]> {
        const compId = this.getCompanyId();
        if (!compId) return [];
        const headers = await this.setAuthorizationHeaders({});
        const url = `${getCompanyApiPath(compId)}/audit?limit=${limit}`;
        const response = await fetch(url, { headers });
        if (!response.ok) {
            throw new Error(`Failed to fetch audit logs: ${response.statusText}`);
        }
        return await response.json();
    }
}

export interface AuditEntry {
    id: string;
    timestamp_unix_ms: number;
    timestamp_formatted: string;
    user_id?: string;
    user_email?: string;
    user_name?: string;
    oidc_issuer?: string;
    oidc_sub?: string;
    ip_address?: string;
    user_agent?: string;
    trace_id?: string;
    session_id?: string;
    module: string;
    action: string;
    human_summary: string;
    technical_details?: Record<string, string>;
}
