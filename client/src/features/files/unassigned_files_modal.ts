import { FilesManager } from "./files_manager.js";
import { I18n } from "../../core/i18n.js";
import { CLASS_HIDDEN } from "../../core/common.js";
import { thumbnailToDataUrl } from "./thumbnail_utils.js";
import { escapeHtml } from "../../core/utils.js";

function formatFileSize(bytes?: number | any): string {
    const num = Number(bytes || 0);
    if (!num || num === 0) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB'];
    const i = Math.floor(Math.log(num) / Math.log(k));
    return parseFloat((num / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
}

export async function showUnassignedFilesModal(
    filesManager: FilesManager,
    onSelectFile: (fileId: number | string) => Promise<void>
): Promise<void> {
    const modal = document.getElementById('unassigned-files-modal');
    const modalBody = document.getElementById('unassigned-files-modal-body');
    const closeBtn = document.getElementById('unassigned-files-modal-close');
    const cancelBtn = document.getElementById('unassigned-files-modal-cancel');

    if (!modal || !modalBody) return;

    modalBody.innerHTML = `
        <div class="inbox-loading-state">
            <div class="spinner"></div>
            <p>${I18n.t('INITIALIZING')}</p>
        </div>
    `;
    modal.classList.remove(CLASS_HIDDEN);
    modal.style.display = 'flex';

    const closeModal = () => {
        modal.classList.add(CLASS_HIDDEN);
        modal.style.display = 'none';
        modalBody.innerHTML = '';
        if (closeBtn) closeBtn.onclick = null;
        if (cancelBtn) cancelBtn.onclick = null;
        modal.onclick = null;
    };

    if (closeBtn) closeBtn.onclick = closeModal;
    if (cancelBtn) cancelBtn.onclick = closeModal;
    modal.onclick = (e) => {
        if (e.target === modal) closeModal();
    };

    try {
        const unassignedFiles = await filesManager.getUnassignedFiles();

        if (!unassignedFiles || unassignedFiles.length === 0) {
            modalBody.innerHTML = `
                <div class="inbox-empty-modal">
                    <span class="inbox-empty-icon">📭</span>
                    <h3>${I18n.t('NO_UNASSIGNED_RECEIPTS')}</h3>
                    <p>${I18n.t('INBOX_EMPTY_DESC')}</p>
                </div>
            `;
            return;
        }

        const itemsHtml = unassignedFiles.map(file => {
            const thumbUrl = thumbnailToDataUrl(file.thumbnail);
            const sizeStr = formatFileSize(file.sizeBytes);
            const dateStr = file.createdAtUnixMs ? new Date(Number(file.createdAtUnixMs)).toLocaleDateString('sv-SE') : '';

            const safeFileName = escapeHtml(file.name || '');
            const displayFileName = safeFileName || 'Namnlös';

            return `
                <div class="unassigned-modal-card" data-file-id="${file.fileId}">
                    <div class="unassigned-card-thumb">
                        ${thumbUrl ? `<img src="${thumbUrl}" alt="${safeFileName || 'Dokument'}">` : `<span class="unassigned-doc-icon">📄</span>`}
                    </div>
                    <div class="unassigned-card-info">
                        <div class="unassigned-card-name" title="${safeFileName}">${displayFileName}</div>
                        <div class="unassigned-card-meta">${dateStr} &bull; ${sizeStr}</div>
                    </div>
                    <div class="unassigned-card-actions">
                        <button type="button" class="btn btn-primary btn-sm attach-file-btn">
                            <span>📎 ${I18n.t('ATTACH_SELECTED')}</span>
                        </button>
                    </div>
                </div>
            `;
        }).join('');

        modalBody.innerHTML = `
            <div class="unassigned-modal-grid">
                ${itemsHtml}
            </div>
        `;

        // Bind attach actions
        const cards = modalBody.querySelectorAll('.unassigned-modal-card');
        cards.forEach(card => {
            const fileId = card.getAttribute('data-file-id');
            const attachBtn = card.querySelector('.attach-file-btn') as HTMLButtonElement | null;
            if (!fileId || !attachBtn) return;

            attachBtn.onclick = async (e) => {
                e.stopPropagation();
                attachBtn.disabled = true;
                attachBtn.textContent = '...';
                try {
                    await onSelectFile(fileId);
                    closeModal();
                } catch (err: any) {
                    console.error("Failed to attach file:", err);
                    alert(err?.message || I18n.t('ERROR_SAVE_FAILED'));
                    attachBtn.disabled = false;
                    attachBtn.textContent = `📎 ${I18n.t('ATTACH_SELECTED')}`;
                }
            };
        });
    } catch (err: any) {
        console.error("Failed to load unassigned files:", err);
        modalBody.innerHTML = `
            <div class="inbox-error-message">
                <p class="text-danger">${escapeHtml(err?.message) || I18n.t('FAILED_TO_LOAD_COMPANIES')}</p>
            </div>
        `;
    }
}
