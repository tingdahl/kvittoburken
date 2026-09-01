import { CONTENT_TYPE_OCTET_STREAM, HEADER_CONTENT_TYPE, HTTP_EVENT_CLICK, HTTP_METHOD_PUT } from "./common.js";

/**
 * Helper function to perform a two-step fetch:
 * 1. Request a JSON payload from the API that contains a signed URL (`url` field).
 * 2. Fetch the actual file data from that signed URL (without forwarding headers like Authorization).
 * 3. Transparently validates response SHA-256 checksum if returned by storage.
 * 
 * @param apiUrl The API endpoint that returns the signed URL JSON
 * @param init Optional RequestInit options (e.g. headers) for the first API call
 * @returns A promise that resolves to the downloaded file's ArrayBuffer
 */
export async function fetchSignedUrlData(apiUrl: string, init?: RequestInit): Promise<ArrayBuffer> {
    const response = await fetch(apiUrl, init);
    if (!response.ok) {
        throw new Error(`Failed to fetch signed URL from API: ${response.statusText}`);
    }

    const { url } = await response.json();
    if (!url) {
        throw new Error("API response did not contain a valid signed URL");
    }

    const fileResponse = await fetch(url);
    if (!fileResponse.ok) {
        const err: any = new Error(`Failed to download file from signed URL: ${fileResponse.statusText}`);
        err.status = fileResponse.status;
        throw err;
    }

    const buffer = await fileResponse.arrayBuffer();

    // Verify SHA-256 checksum if exposed by storage response headers
    const expectedSha256 = fileResponse.headers.get('x-amz-checksum-sha256');
    if (expectedSha256 && typeof crypto !== 'undefined' && crypto.subtle) {
        const hashBuffer = await crypto.subtle.digest('SHA-256', buffer);
        const hashBytes = new Uint8Array(hashBuffer);
        let binary = '';
        for (let i = 0; i < hashBytes.length; i++) {
            binary += String.fromCharCode(hashBytes[i]);
        }
        const calculatedSha256 = btoa(binary);
        if (calculatedSha256 !== expectedSha256) {
            throw new Error('Downloaded file checksum mismatch: data corruption detected');
        }
    }

    return buffer;
}

/**
 * Uploads data directly to a presigned S3 PUT URL, computing and attaching
 * an SHA-256 checksum header transparently.
 *
 * @param uploadUrl Presigned PUT URL
 * @param data File, Blob, ArrayBuffer, or Uint8Array to upload
 * @param contentType Optional Content-Type header
 */
export async function uploadToSignedUrl(
    uploadUrl: string,
    data: Blob | ArrayBuffer | Uint8Array,
    contentType?: string
): Promise<Response> {
    let arrayBuffer: ArrayBuffer;
    let bodyData: BodyInit;

    if (data instanceof ArrayBuffer) {
        arrayBuffer = data;
        bodyData = data;
    } else if (ArrayBuffer.isView(data)) {
        arrayBuffer = data.buffer.slice(data.byteOffset, data.byteOffset + data.byteLength) as ArrayBuffer;
        bodyData = data as unknown as BodyInit;
    } else {
        arrayBuffer = await (data as Blob).arrayBuffer();
        bodyData = data;
    }

    const headers: Record<string, string> = {};
    if (contentType) {
        headers[HEADER_CONTENT_TYPE] = contentType;
    }

    // Transparently compute SHA-256 checksum if Web Cryptography API is available
    if (typeof crypto !== 'undefined' && crypto.subtle) {
        try {
            const hashBuffer = await crypto.subtle.digest('SHA-256', arrayBuffer);
            const hashBytes = new Uint8Array(hashBuffer);
            let binary = '';
            for (let i = 0; i < hashBytes.length; i++) {
                binary += String.fromCharCode(hashBytes[i]);
            }
            headers['x-amz-checksum-sha256'] = btoa(binary);
        } catch (e) {
            console.warn('Could not compute upload checksum:', e);
        }
    }

    const response = await fetch(uploadUrl, {
        method: HTTP_METHOD_PUT,
        headers,
        body: bodyData,
    });

    if (!response.ok) {
        const err: any = new Error(`Direct upload to storage failed: ${response.statusText}`);
        err.status = response.status;
        throw err;
    }

    return response;
}

export function dateStringFromDateNumber(date: number): string {
    return `${getYearFromDateNumber(date)}-${getMonthNumberFromDateNumber(date).toString().padStart(2, '0')}-${getDayOfMonthFromDateNumber(date).toString().padStart(2, '0')}`;
}

export function getMonthNumberFromDateNumber(date: number): number {
    return Math.floor((date % 10000) / 100);
}

export function getYearFromDateNumber(date: number): number {
    return Math.floor(date / 10000);
}

export function getDayOfMonthFromDateNumber(date: number): number {
    return date % 100;
}

export function getDateNumber(date: Date): number {
    return date.getFullYear() * 10000 + (date.getMonth() + 1) * 100 + date.getDate();
}

export function getCurrencyString(amount: number): string {
    const amountInCurrency = amount / 100;
    return new Intl.NumberFormat('sv-SE', { style: 'currency', currency: 'SEK' }).format(amountInCurrency);
}

export interface ConfirmationOptions {
    title: string;
    message: string;
    confirmText?: string;
    cancelText?: string;
    requiredPhrase?: string;
    requiredPhraseLabel?: string;
}

export function showConfirmationDialog(options: ConfirmationOptions): Promise<boolean> {
    return new Promise((resolve) => {
        const overlay = document.createElement('div');
        overlay.className = 'confirm-modal-overlay';

        const card = document.createElement('div');
        card.className = 'confirm-modal-card';

        const title = document.createElement('h3');
        title.textContent = options.title;
        card.appendChild(title);

        const msg = document.createElement('p');
        msg.textContent = options.message;
        card.appendChild(msg);

        let inputField: HTMLInputElement | null = null;
        if (options.requiredPhrase) {
            const label = document.createElement('label');
            label.textContent = options.requiredPhraseLabel || `Skriv "${options.requiredPhrase}" för att bekräfta:`;
            card.appendChild(label);

            inputField = document.createElement('input');
            inputField.type = 'text';
            inputField.placeholder = options.requiredPhrase;
            card.appendChild(inputField);
        }

        const actions = document.createElement('div');
        actions.className = 'confirm-modal-actions';

        const cancelBtn = document.createElement('button');
        cancelBtn.type = 'button';
        cancelBtn.className = 'btn-secondary';
        cancelBtn.textContent = options.cancelText || 'Avbryt';
        actions.appendChild(cancelBtn);

        const confirmBtn = document.createElement('button');
        confirmBtn.type = 'button';
        confirmBtn.className = 'btn-danger';
        confirmBtn.textContent = options.confirmText || 'OK';

        if (options.requiredPhrase) {
            confirmBtn.disabled = true;
            inputField?.addEventListener('input', () => {
                confirmBtn.disabled = inputField.value !== options.requiredPhrase;
            });
        }

        actions.appendChild(confirmBtn);
        card.appendChild(actions);
        overlay.appendChild(card);
        document.body.appendChild(overlay);

        if (inputField) {
            inputField.focus();
        } else {
            confirmBtn.focus();
        }

        const cleanup = () => {
            overlay.classList.add('fade-out');
            setTimeout(() => {
                overlay.remove();
            }, 200);
        };

        cancelBtn.addEventListener(HTTP_EVENT_CLICK, () => {
            cleanup();
            resolve(false);
        });

        confirmBtn.addEventListener(HTTP_EVENT_CLICK, () => {
            cleanup();
            resolve(true);
        });

        const escListener = (e: KeyboardEvent) => {
            if (e.key === 'Escape') {
                document.removeEventListener('keydown', escListener);
                cleanup();
                resolve(false);
            }
        };
        document.addEventListener('keydown', escListener);
    });
}

export interface BusyOptions {
    button?: HTMLButtonElement | HTMLElement | null;
    busyText?: string;
    blockUI?: boolean;
    message?: string;
}

/**
 * Executes an async action while disabling initiating buttons, displaying a spinner,
 * and optionally blocking UI interactions across the page until the action completes.
 */
export async function runWithBusy<T>(
    action: (updateStatus?: (opts: { message?: string; busyText?: string }) => void) => Promise<T>,
    options?: BusyOptions
): Promise<T> {
    const blockUI = options?.blockUI !== false;
    const button = options?.button;
    let originalButtonHtml: string | null = null;
    let originalButtonDisabled: boolean = false;
    let overlay: HTMLElement | null = null;

    if (button) {
        originalButtonDisabled = (button as HTMLButtonElement).disabled || false;
        (button as HTMLButtonElement).disabled = true;
        button.classList.add('btn-loading');
        if (options?.busyText) {
            originalButtonHtml = button.innerHTML;
            button.innerHTML = `<span class="btn-spinner"></span> ${options.busyText}`;
        }
    }

    if (blockUI) {
        overlay = document.createElement('div');
        overlay.className = 'busy-modal-overlay';
        const card = document.createElement('div');
        card.className = 'busy-modal-card';

        const spinner = document.createElement('div');
        spinner.className = 'spinner busy-spinner';
        card.appendChild(spinner);

        const msgEl = document.createElement('p');
        msgEl.className = 'busy-modal-message';
        msgEl.textContent = options?.message || '';
        card.appendChild(msgEl);

        overlay.appendChild(card);
        document.body.appendChild(overlay);
    }

    const updateStatus = (opts: { message?: string; busyText?: string }) => {
        if (opts.message && overlay) {
            const msgEl = overlay.querySelector('.busy-modal-message');
            if (msgEl) {
                msgEl.textContent = opts.message;
            }
        }
        if (opts.busyText && button) {
            button.innerHTML = `<span class="btn-spinner"></span> ${opts.busyText}`;
        }
    };

    try {
        return await action(updateStatus);
    } finally {
        if (button) {
            button.classList.remove('btn-loading');
            (button as HTMLButtonElement).disabled = originalButtonDisabled;
            if (originalButtonHtml !== null) {
                button.innerHTML = originalButtonHtml;
            }
        }
        if (overlay) {
            overlay.classList.add('fade-out');
            setTimeout(() => {
                overlay?.remove();
            }, 150);
        }
    }
}

/**
 * Escapes special HTML characters from an arbitrary string to prevent XSS.
 */
export function escapeHtml(text?: string): string {
    if (!text) return '';
    return text
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;')
        .replace(/'/g, '&#039;');
}


