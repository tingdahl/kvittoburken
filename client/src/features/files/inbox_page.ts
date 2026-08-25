import { PanelHandler, PageManager } from "../../core/pagemanager.js";
import { I18n } from "../../core/i18n.js";
import { FilesManager } from "./files_manager.js";
import { thumbnailToDataUrl } from "./thumbnail_utils.js";
import { showConfirmationDialog } from "../../core/utils.js";
import { files } from "../../proto/compiled_proto.js";

function formatFileSize(bytes?: number | any): string {
    const num = Number(bytes || 0);
    if (!num || num === 0) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB'];
    const i = Math.floor(Math.log(num) / Math.log(k));
    return parseFloat((num / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
}

export class InboxPage extends PanelHandler {
    private filesManager: FilesManager;
    private pageManager: PageManager;
    private panelElement: HTMLElement | null = null;

    constructor(filesManager: FilesManager, pageManager: PageManager) {
        super('inbox-panel');
        this.filesManager = filesManager;
        this.pageManager = pageManager;
    }

    async init(): Promise<void> {
        await super.init();
        this.panelElement = document.getElementById(this.id);
    }

    async refresh(): Promise<void> {
        if (!this.panelElement) return;

        this.panelElement.innerHTML = `
            <div class="panel-header-row">
                <div>
                    <h1 data-i18n="INBOX">${I18n.t('INBOX')}</h1>
                    <p class="panel-subtitle" data-i18n="INBOX_SUBTITLE">${I18n.t('INBOX_SUBTITLE')}</p>
                </div>
            </div>

            <div class="inbox-dropzone" id="inbox-dropzone">
                <span class="inbox-dropzone-icon">📥</span>
                <div class="inbox-dropzone-text">
                    <strong>${I18n.t('UPLOAD_TO_INBOX')}</strong>
                    <p>${I18n.t('DROP_FILES_HERE')}</p>
                </div>
                <input type="file" id="inbox-file-input" class="inbox-file-input" multiple accept="image/*,application/pdf" style="display: none;" />
            </div>

            <div id="inbox-gallery-container" class="inbox-gallery-container">
                <div class="inbox-loading-state">
                    <div class="spinner"></div>
                    <p>${I18n.t('INITIALIZING')}</p>
                </div>
            </div>
        `;

        this.bindDropzone();
        await this.loadGallery();
    }

    private bindDropzone(): void {
        const dropzone = this.panelElement?.querySelector('#inbox-dropzone') as HTMLElement | null;
        const fileInput = this.panelElement?.querySelector('#inbox-file-input') as HTMLInputElement | null;

        if (!dropzone || !fileInput) return;

        const handleFiles = async (filesList: FileList | null) => {
            if (!filesList || filesList.length === 0) return;

            const textEl = dropzone.querySelector('.inbox-dropzone-text strong');
            if (textEl) textEl.textContent = `⏳ ${I18n.t('UPLOAD_IN_PROGRESS')}`;

            for (let i = 0; i < filesList.length; i++) {
                const file = filesList[i];
                try {
                    await this.filesManager.uploadFile(file, {
                        type: files.ReferenceType.UNASSIGNED,
                        id: 0
                    });
                } catch (err: any) {
                    console.error("Failed to upload to inbox:", err);
                    alert(err?.message || I18n.t('ERROR_UPLOAD_FAILED'));
                }
            }

            await this.loadGallery();
            if (textEl) textEl.textContent = I18n.t('UPLOAD_TO_INBOX');
        };

        dropzone.addEventListener('click', () => {
            fileInput.click();
        });

        fileInput.addEventListener('change', () => {
            handleFiles(fileInput.files);
            fileInput.value = '';
        });

        dropzone.addEventListener('dragover', (e) => {
            e.preventDefault();
            e.stopPropagation();
            dropzone.classList.add('dragover');
        });

        dropzone.addEventListener('dragleave', (e) => {
            e.preventDefault();
            e.stopPropagation();
            dropzone.classList.remove('dragover');
        });

        dropzone.addEventListener('drop', (e) => {
            e.preventDefault();
            e.stopPropagation();
            dropzone.classList.remove('dragover');
            if (e.dataTransfer?.files) {
                handleFiles(e.dataTransfer.files);
            }
        });
    }

    private async loadGallery(): Promise<void> {
        const container = this.panelElement?.querySelector('#inbox-gallery-container');
        if (!container) return;

        try {
            const unassignedFiles = await this.filesManager.getUnassignedFiles(true);

            if (!unassignedFiles || unassignedFiles.length === 0) {
                container.innerHTML = `
                    <div class="inbox-empty-state">
                        <span class="inbox-empty-icon">📭</span>
                        <h3>${I18n.t('INBOX_EMPTY_TITLE')}</h3>
                        <p>${I18n.t('INBOX_EMPTY_DESC')}</p>
                    </div>
                `;
                return;
            }

            const cardsHtml = unassignedFiles.map(file => {
                const thumbUrl = thumbnailToDataUrl(file.thumbnail);
                const sizeStr = formatFileSize(file.sizeBytes);
                const dateStr = file.createdAtUnixMs ? new Date(Number(file.createdAtUnixMs)).toLocaleDateString('sv-SE') : '';

                return `
                    <div class="unassigned-card inbox-card" data-file-id="${file.fileId}">
                        <div class="unassigned-card-thumb" title="${I18n.t('VIEW_DOCUMENT')}">
                            ${thumbUrl ? `<img src="${thumbUrl}" alt="${file.name || 'Dokument'}">` : `<span class="unassigned-doc-icon">📄</span>`}
                        </div>
                        <div class="unassigned-card-info">
                            <div class="unassigned-card-name" title="${file.name}">${file.name || 'Namnlös'}</div>
                            <div class="unassigned-card-meta">${dateStr} &bull; ${sizeStr}</div>
                        </div>
                        <div class="unassigned-card-actions">
                            <button type="button" class="btn btn-secondary btn-sm inbox-view-btn" title="${I18n.t('VIEW_DOCUMENT')}">
                                <span>👁️</span>
                            </button>
                            <button type="button" class="btn btn-danger btn-sm inbox-delete-btn" title="${I18n.t('DELETE')}">
                                <span>🗑️</span>
                            </button>
                        </div>
                    </div>
                `;
            }).join('');

            container.innerHTML = `
                <div class="inbox-grid">
                    ${cardsHtml}
                </div>
            `;

            // Bind card event listeners
            const cards = container.querySelectorAll('.unassigned-card');
            cards.forEach(card => {
                const fileId = card.getAttribute('data-file-id');
                if (!fileId) return;

                const viewBtn = card.querySelector('.inbox-view-btn') as HTMLButtonElement | null;
                const thumbEl = card.querySelector('.unassigned-card-thumb') as HTMLElement | null;
                const deleteBtn = card.querySelector('.inbox-delete-btn') as HTMLButtonElement | null;

                const openViewer = (e: Event) => {
                    e.stopPropagation();
                    try {
                        const url = this.filesManager.getViewFileUrl(fileId);
                        window.open(url, '_blank');
                    } catch (err: any) {
                        console.error("Failed to open file:", err);
                        alert(err?.message || I18n.t('ERROR_FILE_NOT_FOUND'));
                    }
                };

                if (viewBtn) viewBtn.onclick = openViewer;
                if (thumbEl) thumbEl.onclick = openViewer;

                if (deleteBtn) {
                    deleteBtn.onclick = async (e) => {
                        e.stopPropagation();
                        const confirmed = await showConfirmationDialog({
                            title: I18n.t('CONFIRM_DELETE_FILE'),
                            message: I18n.t('CONFIRM_DELETE_FILE'),
                            confirmText: I18n.t('DELETE'),
                            cancelText: I18n.t('CANCEL')
                        });
                        if (!confirmed) return;

                        try {
                            await this.filesManager.deleteFile(fileId);
                            await this.loadGallery();
                        } catch (err: any) {
                            console.error("Failed to delete inbox file:", err);
                            alert(err?.message || I18n.t('ERROR_DELETE_FAILED'));
                        }
                    };
                }
            });
        } catch (err: any) {
            console.error("Failed to load inbox gallery:", err);
            container.innerHTML = `
                <div class="inbox-error-message">
                    <p style="color: #ef4444;">${err?.message || I18n.t('FAILED_TO_LOAD_COMPANIES')}</p>
                </div>
            `;
        }
    }
}
