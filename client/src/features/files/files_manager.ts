import { files } from "../../proto/compiled_proto.js";
import { fetchSignedUrlData } from "../../core/utils.js";
import { I18n } from "../../core/i18n.js";
import type { CompanyManager } from "../company/company_manager.js";
import { generateMicroThumbnail } from "./thumbnail_utils.js";

export class FilesManager {
    private cache: files.IFilesCatalogProto | null = null;
    public companyManager: CompanyManager;

    constructor(companyManager: CompanyManager) {
        this.cache = null;
        this.companyManager = companyManager;
    }

    public clearCache(): void {
        this.cache = null;
    }

    async getFilesCatalog(forceRefresh: boolean = false): Promise<files.IFilesCatalogProto> {
        if (this.cache !== null && !forceRefresh) {
            return this.cache;
        }
        return await this.fetchFilesCatalog();
    }

    private async fetchFilesCatalog(): Promise<files.IFilesCatalogProto> {
        const companyId = this.companyManager.getCompanyDetails()?.id;
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        const apiUrl = `/api/v1/companies/${companyId}/files`;

        try {
            const buffer = await fetchSignedUrlData(apiUrl, { headers });
            const catalog = files.FilesCatalogProto.decode(new Uint8Array(buffer));
            this.cache = catalog;
            return catalog;
        } catch (error) {
            // If the catalog file doesn't exist yet, return empty catalog
            console.warn("Could not load files catalog, using empty catalog:", error);
            const emptyCatalog: files.IFilesCatalogProto = { files: [] };
            this.cache = emptyCatalog;
            return emptyCatalog;
        }
    }

    async getFiles(forceRefresh: boolean = false): Promise<files.IFileMetadataProto[]> {
        const catalog = await this.getFilesCatalog(forceRefresh);
        return catalog.files || [];
    }

    async getFilesForTransaction(transactionId: number, forceRefresh: boolean = false): Promise<files.IFileMetadataProto[]> {
        const allFiles = await this.getFiles(forceRefresh);
        return allFiles.filter(f => 
            f.reference?.type === files.ReferenceType.TRANSACTION && 
            f.reference?.id === transactionId
        );
    }

    async getUnassignedFiles(forceRefresh: boolean = false): Promise<files.IFileMetadataProto[]> {
        const allFiles = await this.getFiles(forceRefresh);
        return allFiles.filter(f => 
            !f.reference || 
            f.reference.type === files.ReferenceType.UNASSIGNED || 
            !f.reference.id
        );
    }

    async uploadFile(file: File, reference?: files.IFileReferenceProto): Promise<files.IFileMetadataProto> {
        const companyId = this.companyManager.getCompanyDetails()?.id;
        if (!companyId) {
            throw new Error("No company selected");
        }

        // 1. Generate client-side micro-thumbnail
        const thumbnailBytes = await generateMicroThumbnail(file);
        const thumbnailArray = thumbnailBytes ? Array.from(thumbnailBytes) : undefined;

        // 2. Request pre-signed upload URL from backend
        const headers = await this.companyManager.setAuthorizationHeaders({
            'Content-Type': 'application/x-protobuf'
        });

        const reqMsg = files.RequestFileUploadRequestProto.create({
            name: file.name,
            sizeBytes: file.size,
            thumbnail: thumbnailBytes || undefined,
            reference: reference || {
                type: files.ReferenceType.UNASSIGNED,
                id: 0
            }
        });
        const reqBody = files.RequestFileUploadRequestProto.encode(reqMsg).finish();

        const reqUrl = `/api/v1/companies/${companyId}/files/request-upload`;
        const response = await fetch(reqUrl, {
            method: 'POST',
            headers,
            body: reqBody.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            const errText = await response.text();
            throw new Error(errText || I18n.t('ERROR_UPLOAD_FAILED'));
        }

        const respBuffer = await response.arrayBuffer();
        const respMsg = files.RequestFileUploadResponseProto.decode(new Uint8Array(respBuffer));
        const fileId = respMsg.fileId;
        const uploadUrl = respMsg.uploadUrl;
        if (!uploadUrl || fileId == null) {
            throw new Error("No upload URL returned from server");
        }

        // 3. Direct upload binary to S3/GCS
        const uploadResponse = await fetch(uploadUrl, {
            method: 'PUT',
            body: file,
            headers: {
                'Content-Type': file.type || 'application/octet-stream'
            }
        });

        if (!uploadResponse.ok) {
            throw new Error(`Direct upload to storage failed: ${uploadResponse.statusText}`);
        }

        // 4. Update local cache
        const newMeta: files.IFileMetadataProto = {
            fileId: fileId,
            name: file.name,
            sizeBytes: file.size,
            thumbnail: thumbnailBytes || undefined,
            reference: reference || {
                type: files.ReferenceType.UNASSIGNED,
                id: 0
            },
            createdAtUnixMs: Date.now(),
            updatedAtUnixMs: Date.now()
        };

        if (this.cache) {
            if (!this.cache.files) this.cache.files = [];
            this.cache.files.push(newMeta);
        }

        return newMeta;
    }

    async setFileReference(fileId: number | string, reference: files.IFileReferenceProto): Promise<void> {
        const companyId = this.companyManager.getCompanyDetails()?.id;
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({
            'Content-Type': 'application/x-protobuf'
        });

        const reqMsg = files.UpdateFileReferenceRequestProto.create({
            type: reference.type,
            id: reference.id
        });
        const reqBody = files.UpdateFileReferenceRequestProto.encode(reqMsg).finish();

        const url = `/api/v1/companies/${companyId}/files/${fileId}/reference`;
        const response = await fetch(url, {
            method: 'PUT',
            headers,
            body: reqBody.slice().buffer as ArrayBuffer
        });

        if (!response.ok) {
            throw new Error(I18n.t('ERROR_SAVE_FAILED'));
        }

        if (this.cache?.files) {
            const numId = Number(fileId);
            const found = this.cache.files.find(f => f.fileId === numId);
            if (found) {
                found.reference = reference;
            }
        }
    }

    async deleteFile(fileId: number | string): Promise<void> {
        const companyId = this.companyManager.getCompanyDetails()?.id;
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        const url = `/api/v1/companies/${companyId}/files/${fileId}`;
        const response = await fetch(url, {
            method: 'DELETE',
            headers
        });

        if (!response.ok) {
            throw new Error(I18n.t('ERROR_DELETE_FAILED'));
        }

        if (this.cache?.files) {
            const numId = Number(fileId);
            this.cache.files = this.cache.files.filter(f => f.fileId !== numId);
        }
    }

    async getDownloadUrl(fileId: number | string): Promise<string> {
        const companyId = this.companyManager.getCompanyDetails()?.id;
        if (!companyId) {
            throw new Error("No company selected");
        }

        const headers = await this.companyManager.setAuthorizationHeaders({});
        const url = `/api/v1/companies/${companyId}/files/${fileId}/download`;
        const response = await fetch(url, { headers });

        if (!response.ok) {
            throw new Error(I18n.t('ERROR_FILE_NOT_FOUND'));
        }

        const data = await response.json();
        return data.url;
    }

    getViewFileUrl(fileId: number | string): string {
        const companyId = this.companyManager.getCompanyDetails()?.id;
        if (!companyId) {
            throw new Error("No company selected");
        }
        return `/viewfile/${companyId}/${fileId}`;
    }
}
