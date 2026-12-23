import { appExtension } from '@app-extension';
import { I18n } from './i18n.js';

export const WRITE_ACTION_ATTR = 'data-write-action';
export const READ_ONLY_DISABLED_CLASS = 'read-only-disabled';

function isFormControl(el: HTMLElement): el is HTMLButtonElement | HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement {
    return (
        el instanceof HTMLButtonElement ||
        el instanceof HTMLInputElement ||
        el instanceof HTMLSelectElement ||
        el instanceof HTMLTextAreaElement
    );
}

/**
 * Reports whether the application is currently in read-only mode (e.g. inactive subscription).
 */
export function isReadOnlyMode(companyId?: string | null): boolean {
    if (companyId !== undefined && appExtension.isReadOnly(companyId)) {
        return true;
    }
    return typeof document !== 'undefined' && document.body.classList.contains('read-only');
}

/**
 * Disables or restores every element marked with `data-write-action` under `root`.
 * Preserves pre-existing `disabled` states and `title` attributes so controls disabled for
 * other reasons (e.g. standard accounts, locked dates, unbalanced forms) stay disabled.
 */
export function applyReadOnlyControlState(root: ParentNode, readOnly: boolean): void {
    const reason = I18n.t('ERROR_SUBSCRIPTION_REQUIRED');
    const elements = root.querySelectorAll<HTMLElement>(`[${WRITE_ACTION_ATTR}]`);

    elements.forEach((el) => {
        if (isFormControl(el)) {
            if (readOnly) {
                if (!el.disabled) {
                    el.dataset.disabledByReadOnly = 'true';
                    el.disabled = true;
                }
                if (el.dataset.prevTitle === undefined) {
                    el.dataset.prevTitle = el.getAttribute('title') ?? '';
                }
                el.title = reason;
            } else {
                if (el.dataset.disabledByReadOnly === 'true') {
                    el.disabled = false;
                    delete el.dataset.disabledByReadOnly;
                }
                if (el.dataset.prevTitle !== undefined) {
                    if (el.dataset.prevTitle) {
                        el.setAttribute('title', el.dataset.prevTitle);
                    } else {
                        el.removeAttribute('title');
                    }
                    delete el.dataset.prevTitle;
                }
            }
        } else {
            if (readOnly) {
                el.classList.add(READ_ONLY_DISABLED_CLASS);
                el.setAttribute('aria-disabled', 'true');
                if (el.dataset.prevTitle === undefined) {
                    el.dataset.prevTitle = el.getAttribute('title') ?? '';
                }
                el.title = reason;
            } else {
                el.classList.remove(READ_ONLY_DISABLED_CLASS);
                el.removeAttribute('aria-disabled');
                if (el.dataset.prevTitle !== undefined) {
                    if (el.dataset.prevTitle) {
                        el.setAttribute('title', el.dataset.prevTitle);
                    } else {
                        el.removeAttribute('title');
                    }
                    delete el.dataset.prevTitle;
                }
            }
        }
    });
}
