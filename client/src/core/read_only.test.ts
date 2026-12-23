import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { appExtension } from '@app-extension';
import { I18n } from './i18n.js';
import { isReadOnlyMode, applyReadOnlyControlState, READ_ONLY_DISABLED_CLASS } from './read_only.js';

describe('read_only helper', () => {
    beforeEach(() => {
        document.body.className = '';
        document.body.innerHTML = '';
        I18n.setTranslations({
            ERROR_SUBSCRIPTION_REQUIRED: 'Aktiv prenumeration krävs för att göra ändringar.',
        });
    });

    afterEach(() => {
        vi.restoreAllMocks();
        document.body.className = '';
    });

    it('detects read-only mode via appExtension or body.read-only class', () => {
        expect(isReadOnlyMode('1')).toBe(false);

        document.body.classList.add('read-only');
        expect(isReadOnlyMode()).toBe(true);
        expect(isReadOnlyMode('1')).toBe(true);

        document.body.classList.remove('read-only');
        vi.spyOn(appExtension, 'isReadOnly').mockReturnValue(true);
        expect(isReadOnlyMode('1')).toBe(true);
        expect(isReadOnlyMode()).toBe(false);
    });

    it('disables write actions and preserves non-write controls and pre-disabled states', () => {
        document.body.innerHTML = `
            <div id="root">
                <button type="button" id="write-btn" title="Add item" data-write-action>Add</button>
                <button type="button" id="already-disabled-btn" title="Locked" disabled data-write-action>Standard</button>
                <input type="text" id="write-input" data-write-action />
                <select id="write-select" data-write-action><option>A</option></select>
                <div id="dropzone" data-write-action>Drop</div>
                <button type="button" id="export-btn">Export</button>
            </div>
        `;
        const root = document.querySelector('#root')!;
        const writeBtn = document.querySelector('#write-btn') as HTMLButtonElement;
        const alreadyDisabledBtn = document.querySelector('#already-disabled-btn') as HTMLButtonElement;
        const writeInput = document.querySelector('#write-input') as HTMLInputElement;
        const writeSelect = document.querySelector('#write-select') as HTMLSelectElement;
        const dropzone = document.querySelector('#dropzone')!;
        const exportBtn = document.querySelector('#export-btn') as HTMLButtonElement;

        applyReadOnlyControlState(root, true);

        expect(writeBtn.disabled).toBe(true);
        expect(writeBtn.title).toBe('Aktiv prenumeration krävs för att göra ändringar.');
        expect(alreadyDisabledBtn.disabled).toBe(true);
        expect(alreadyDisabledBtn.title).toBe('Aktiv prenumeration krävs för att göra ändringar.');
        expect(writeInput.disabled).toBe(true);
        expect(writeSelect.disabled).toBe(true);
        expect(dropzone.classList.contains(READ_ONLY_DISABLED_CLASS)).toBe(true);
        expect(dropzone.getAttribute('aria-disabled')).toBe('true');
        expect(exportBtn.disabled).toBe(false);

        applyReadOnlyControlState(root, false);

        expect(writeBtn.disabled).toBe(false);
        expect(writeBtn.title).toBe('Add item');
        expect(alreadyDisabledBtn.disabled).toBe(true);
        expect(alreadyDisabledBtn.title).toBe('Locked');
        expect(writeInput.disabled).toBe(false);
        expect(writeSelect.disabled).toBe(false);
        expect(dropzone.classList.contains(READ_ONLY_DISABLED_CLASS)).toBe(false);
        expect(dropzone.getAttribute('aria-disabled')).toBeNull();
        expect(exportBtn.disabled).toBe(false);
    });
});
