import { files } from "../../proto/compiled_proto.js";
import { getYearFromDateNumber } from "../../core/utils.js";
import { I18n } from "../../core/i18n.js";
import { ZipWriter } from "../../core/zip.js";
import type { AccountingManager } from "./accounting_manager.js";

const MAX_VOLUME_BYTES = 500 * 1024 * 1024; // 500 MB threshold

interface DocumentExportItem {
    fileId: number;
    transactionId: number;
    originalName: string;
    targetName: string;
    sizeBytes: number;
}

export class ExportDocumentsModal {
    private accountingManager: AccountingManager;
    private year: number;
    private modalElement: HTMLElement | null = null;
    private isCancelled = false;

    constructor(accountingManager: AccountingManager, year: number = 0) {
        this.accountingManager = accountingManager;
        this.year = year;
    }

    public static async startExport(accountingManager: AccountingManager, year: number = 0): Promise<void> {
        const modal = new ExportDocumentsModal(accountingManager, year);
        await modal.run();
    }

    public async run(): Promise<void> {
        const companyManager = this.accountingManager.companyManager;
        const filesManager = companyManager.getFilesManager();
        const compId = companyManager.getCompanyId() || 'company';
        const yearStr = this.year > 0 ? String(this.year) : 'all';

        // 1. Gather relevant transactions
        const allTransactions = await this.accountingManager.getTransactions(false);
        const targetTransactions = allTransactions.filter(tx => {
            if (this.year > 0) {
                return getYearFromDateNumber(tx.dateId ?? 0) === this.year;
            }
            return true;
        });

        const txIdSet = new Set<number>();
        for (const tx of targetTransactions) {
            if (tx.transactionId != null) {
                txIdSet.add(tx.transactionId);
            }
        }

        // 2. Gather matching files
        const allFiles = await filesManager.getFiles(false);
        const matchingFiles = allFiles.filter(f => {
            if (f.fileId == null) return false;
            if (f.reference?.type === files.ReferenceType.TRANSACTION && f.reference?.id != null) {
                const txId = typeof f.reference.id === 'number' ? f.reference.id : (f.reference.id as any).toNumber();
                return txIdSet.has(txId);
            }
            return false;
        });

        if (matchingFiles.length === 0) {
            this.showEmptyStateDialog();
            return;
        }

        // 3. Group and build export queue
        const filesByTx = new Map<number, files.IFileMetadataProto[]>();
        for (const f of matchingFiles) {
            const txId = typeof f.reference!.id === 'number' ? f.reference!.id : (f.reference!.id as any).toNumber();
            if (!filesByTx.has(txId)) {
                filesByTx.set(txId, []);
            }
            filesByTx.get(txId)!.push(f);
        }

        const exportQueue: DocumentExportItem[] = [];
        for (const [txId, txFiles] of filesByTx.entries()) {
            // Sort files deterministically by fileId
            txFiles.sort((a, b) => (a.fileId ?? 0) - (b.fileId ?? 0));

            txFiles.forEach((file, index) => {
                const numIndex = String(index + 1).padStart(2, '0');
                const origName = file.name || 'document';
                const dotIndex = origName.lastIndexOf('.');
                const ext = dotIndex >= 0 ? origName.substring(dotIndex) : '.bin';
                const targetName = `${txId}-${numIndex}${ext}`;

                exportQueue.push({
                    fileId: file.fileId!,
                    transactionId: txId,
                    originalName: origName,
                    targetName,
                    sizeBytes: typeof file.sizeBytes === 'number' ? file.sizeBytes : Number(file.sizeBytes || 0)
                });
            });
        }

        // 4. Show Progress Modal
        this.renderModal(exportQueue.length);

        // 5. Download and ZIP
        const zipWriter = new ZipWriter();
        let volumeIndex = 1;
        let volumesCreated = 0;
        const totalFiles = exportQueue.length;

        const now = new Date();
        const pad = (n: number) => String(n).padStart(2, '0');
        const ts = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}_${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;

        for (let i = 0; i < totalFiles; i++) {
            if (this.isCancelled) {
                this.close();
                return;
            }

            const item = exportQueue[i];
            const currentNum = i + 1;
            this.updateProgress(currentNum, totalFiles, item.targetName, volumeIndex);

            try {
                const downloadUrl = await filesManager.getDownloadUrl(item.fileId);
                const response = await fetch(downloadUrl);
                if (!response.ok) {
                    throw new Error(`HTTP ${response.status}`);
                }
                const arrayBuffer = await response.arrayBuffer();

                // If adding this file crosses the 500MB threshold, flush current volume first
                if (zipWriter.getFileCount() > 0 && zipWriter.getCurrentSize() + arrayBuffer.byteLength > MAX_VOLUME_BYTES) {
                    const volFilename = `underlag_${compId}_${yearStr}_del${volumeIndex}_${ts}.zip`;
                    zipWriter.download(volFilename);
                    volumesCreated++;
                    volumeIndex++;
                    zipWriter.reset();
                }

                zipWriter.addFile(item.targetName, arrayBuffer);
            } catch (err) {
                console.error(`Failed to export document ${item.targetName} (ID ${item.fileId}):`, err);
            }
        }

        // Finalize remaining ZIP volume
        if (zipWriter.getFileCount() > 0) {
            let finalFilename = '';
            if (volumesCreated === 0) {
                finalFilename = `underlag_${compId}_${yearStr}_${ts}.zip`;
            } else {
                finalFilename = `underlag_${compId}_${yearStr}_del${volumeIndex}_${ts}.zip`;
            }
            zipWriter.download(finalFilename);
            volumesCreated++;
        }

        this.showCompleteState(volumesCreated);
    }

    private renderModal(totalCount: number): void {
        this.close();

        const title = I18n.t('EXPORT_DOCUMENTS_TITLE') || 'Exportera verifikationsunderlag';
        const initialStatus = I18n.t('EXPORT_DOCUMENTS_PROGRESS', { current: '1', total: String(totalCount) }) || `Hanterar fil 1 av ${totalCount}`;

        this.modalElement = document.createElement('div');
        this.modalElement.className = 'export-doc-modal-overlay';
        this.modalElement.innerHTML = `
            <div class="export-doc-modal-card">
                <div class="export-doc-modal-header">
                    <span class="export-doc-modal-icon">📦</span>
                    <div>
                        <h3 class="export-doc-modal-title">${title}</h3>
                        <p class="export-doc-modal-period">Period: ${this.year > 0 ? this.year : (I18n.t('ALL_YEARS') || 'Alla år')}</p>
                    </div>
                </div>
                <div class="export-doc-modal-body">
                    <div class="export-doc-progress-info">
                        <span id="export-doc-status-text" class="font-medium">${initialStatus}</span>
                        <span id="export-doc-percent-text" class="text-muted text-sm">0%</span>
                    </div>
                    <div class="export-doc-progress-bar-bg">
                        <div id="export-doc-progress-bar-fill" class="export-doc-progress-bar-fill" style="width: 0%;"></div>
                    </div>
                    <p id="export-doc-current-filename" class="export-doc-current-file text-muted text-xs font-mono"></p>
                </div>
                <div class="export-doc-modal-footer">
                    <button type="button" id="export-doc-cancel-btn" class="btn btn-secondary btn-sm">
                        ${I18n.t('CANCEL') || 'Avbryt'}
                    </button>
                </div>
            </div>
        `;

        document.body.appendChild(this.modalElement);

        const cancelBtn = this.modalElement.querySelector('#export-doc-cancel-btn') as HTMLButtonElement | null;
        if (cancelBtn) {
            cancelBtn.onclick = () => {
                this.isCancelled = true;
                this.close();
            };
        }
    }

    private updateProgress(current: number, total: number, filename: string, volumeIndex: number): void {
        if (!this.modalElement) return;

        const percent = Math.min(100, Math.round(((current - 1) / total) * 100));
        let statusText = I18n.t('EXPORT_DOCUMENTS_PROGRESS', { current: String(current), total: String(total) }) || `Hanterar fil ${current} av ${total}`;
        if (volumeIndex > 1) {
            statusText += ` (${I18n.t('EXPORT_DOCUMENTS_PART', { part: String(volumeIndex) }) || `Del ${volumeIndex}`})`;
        }

        const statusEl = this.modalElement.querySelector('#export-doc-status-text');
        if (statusEl) statusEl.textContent = statusText;

        const percentEl = this.modalElement.querySelector('#export-doc-percent-text');
        if (percentEl) percentEl.textContent = `${percent}%`;

        const barFill = this.modalElement.querySelector('#export-doc-progress-bar-fill') as HTMLElement | null;
        if (barFill) barFill.style.width = `${percent}%`;

        const filenameEl = this.modalElement.querySelector('#export-doc-current-filename');
        if (filenameEl) filenameEl.textContent = filename;
    }

    private showCompleteState(volumesCreated: number): void {
        if (!this.modalElement) return;

        const barFill = this.modalElement.querySelector('#export-doc-progress-bar-fill') as HTMLElement | null;
        if (barFill) barFill.style.width = '100%';

        const percentEl = this.modalElement.querySelector('#export-doc-percent-text');
        if (percentEl) percentEl.textContent = '100%';

        const completeMsg = volumesCreated > 1
            ? (I18n.t('EXPORT_DOCUMENTS_COMPLETE_MULTI', { count: String(volumesCreated) }) || `Klart! ${volumesCreated} st ZIP-arkiv har laddats ner.`)
            : (I18n.t('EXPORT_DOCUMENTS_COMPLETE') || 'Klart! ZIP-arkivet har laddats ner.');

        const statusEl = this.modalElement.querySelector('#export-doc-status-text');
        if (statusEl) {
            statusEl.innerHTML = `<span class="text-success font-semibold">✓ ${completeMsg}</span>`;
        }

        const filenameEl = this.modalElement.querySelector('#export-doc-current-filename');
        if (filenameEl) filenameEl.textContent = '';

        const cancelBtn = this.modalElement.querySelector('#export-doc-cancel-btn') as HTMLButtonElement | null;
        if (cancelBtn) {
            cancelBtn.textContent = I18n.t('CLOSE') || 'Stäng';
            cancelBtn.className = 'btn btn-primary btn-sm';
            cancelBtn.onclick = () => this.close();
        }

        setTimeout(() => {
            if (this.modalElement) {
                this.close();
            }
        }, 3500);
    }

    private showEmptyStateDialog(): void {
        const msg = I18n.t('EXPORT_DOCUMENTS_NO_FILES') || 'Inga underlag hittades för det valda året.';
        const title = I18n.t('EXPORT_DOCUMENTS_TITLE') || 'Exportera verifikationsunderlag';

        const dialog = document.createElement('div');
        dialog.className = 'export-doc-modal-overlay';
        dialog.innerHTML = `
            <div class="export-doc-modal-card">
                <div class="export-doc-modal-header">
                    <span class="export-doc-modal-icon">ℹ️</span>
                    <div>
                        <h3 class="export-doc-modal-title">${title}</h3>
                        <p class="export-doc-modal-period">Period: ${this.year > 0 ? this.year : (I18n.t('ALL_YEARS') || 'Alla år')}</p>
                    </div>
                </div>
                <div class="export-doc-modal-body">
                    <p class="text-muted">${msg}</p>
                </div>
                <div class="export-doc-modal-footer">
                    <button type="button" id="export-doc-empty-ok-btn" class="btn btn-primary btn-sm">
                        ${I18n.t('CLOSE') || 'Stäng'}
                    </button>
                </div>
            </div>
        `;
        document.body.appendChild(dialog);
        dialog.querySelector('#export-doc-empty-ok-btn')?.addEventListener('click', () => {
            dialog.remove();
        });
    }

    public close(): void {
        if (this.modalElement) {
            this.modalElement.remove();
            this.modalElement = null;
        }
    }
}
