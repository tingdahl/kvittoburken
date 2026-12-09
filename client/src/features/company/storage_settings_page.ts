import { PanelHandler } from '@tingdahl/tsutils/ui';
import { I18n } from '../../core/i18n.js';
import { loadCapabilities } from '../../core/capabilities.js';
import { API_LOCAL_STORAGE_PATH, CLASS_HIDDEN, HTTP_EVENT_CLICK, HTTP_METHOD_POST } from '../../core/common.js';
import { runWithBusy } from '../../core/utils.js';

interface LocalStorageStatus {
    configured: boolean;
    path: string;
    size_bytes: number;
}

interface LocalStorageActionResponse {
    cancelled: boolean;
    status: LocalStorageStatus;
}

function formatFileSize(bytes: number): string {
    if (!bytes || bytes < 0) return '0 B';
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

export class StorageSettingsPage extends PanelHandler {
    private firstRunSectionId = 'storage-first-run-section';
    private activeSectionId = 'storage-active-section';
    private currentPathId = 'storage-current-path';
    private currentSizeId = 'storage-current-size';
    private newBtnId = 'storage-new-btn';
    private openBtnId = 'storage-open-btn';
    private saveAsBtnId = 'storage-save-as-btn';
    private saveAsHelpId = 'storage-save-as-help';
    private statusId = 'storage-settings-status';

    private onStorageActivated: () => Promise<void>;

    constructor(onStorageActivated: () => Promise<void>) {
        super('storage-settings-panel');
        this.onStorageActivated = onStorageActivated;
    }

    async init(): Promise<void> {
        await super.init();
        document.getElementById(this.newBtnId)?.addEventListener(HTTP_EVENT_CLICK, () => this.performAction('new'));
        document.getElementById(this.openBtnId)?.addEventListener(HTTP_EVENT_CLICK, () => this.performAction('open'));
        document.getElementById(this.saveAsBtnId)?.addEventListener(HTTP_EVENT_CLICK, () => this.performAction('save-as'));
    }

    private setStatus(msg: string, isError: boolean = false): void {
        const el = document.getElementById(this.statusId);
        if (!el) return;
        el.textContent = msg;
        el.className = msg
            ? `settings-status ${isError ? 'status-error' : 'status-success'}`
            : 'settings-status';
    }

    private renderStatus(status: LocalStorageStatus): void {
        const firstRunEl = document.getElementById(this.firstRunSectionId);
        const activeEl = document.getElementById(this.activeSectionId);
        const pathEl = document.getElementById(this.currentPathId);
        const sizeEl = document.getElementById(this.currentSizeId);
        const saveAsBtn = document.getElementById(this.saveAsBtnId);
        const saveAsHelp = document.getElementById(this.saveAsHelpId);

        if (firstRunEl) firstRunEl.classList.toggle(CLASS_HIDDEN, status.configured);
        if (activeEl) activeEl.classList.toggle(CLASS_HIDDEN, !status.configured);
        if (saveAsBtn) saveAsBtn.classList.toggle(CLASS_HIDDEN, !status.configured);
        if (saveAsHelp) saveAsHelp.classList.toggle(CLASS_HIDDEN, !status.configured);

        if (pathEl) pathEl.textContent = status.path || '';
        if (sizeEl) sizeEl.textContent = formatFileSize(status.size_bytes || 0);
    }

    async refresh(): Promise<void> {
        this.setStatus('');
        try {
            const resp = await fetch(API_LOCAL_STORAGE_PATH, { cache: 'no-store' });
            if (!resp.ok) {
                throw new Error(I18n.t('STORAGE_ERROR'));
            }
            const status: LocalStorageStatus = await resp.json();
            this.renderStatus(status);
        } catch (err: any) {
            this.setStatus(err?.message || I18n.t('STORAGE_ERROR'), true);
        }
    }

    private async performAction(action: 'open' | 'new' | 'save-as'): Promise<void> {
        const btnId = action === 'new' ? this.newBtnId : action === 'open' ? this.openBtnId : this.saveAsBtnId;
        const btn = document.getElementById(btnId) as HTMLButtonElement | null;
        this.setStatus('');

        try {
            let result: LocalStorageActionResponse | null = null;
            await runWithBusy(async () => {
                const resp = await fetch(`${API_LOCAL_STORAGE_PATH}/${action}`, {
                    method: HTTP_METHOD_POST,
                });
                if (!resp.ok) {
                    const txt = await resp.text().catch(() => '');
                    throw new Error(txt || I18n.t('STORAGE_ERROR'));
                }
                result = await resp.json();
            }, { button: btn });

            if (!result || (result as LocalStorageActionResponse).cancelled) {
                return;
            }
            const status = (result as LocalStorageActionResponse).status;
            this.renderStatus(status);

            await loadCapabilities();
            const key = action === 'save-as' ? 'STORAGE_SAVED_AS_SUCCESS' : 'STORAGE_SWITCHED_SUCCESS';
            this.setStatus(I18n.t(key, { path: status.path }), false);

            await this.onStorageActivated();
        } catch (err: any) {
            this.setStatus(err?.message || I18n.t('STORAGE_ERROR'), true);
        }
    }
}
