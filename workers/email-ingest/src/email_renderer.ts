import {
    DEFAULT_BROWSER_RUN_API_BASE,
    Env,
    InlineCidAsset,
    MIME_TYPE_JPEG,
    MIME_TYPE_PNG,
    RenderableEmailBody,
} from './types.js';

const MAX_RENDER_HTML_BYTES = 20 * 1024 * 1024; // 20 MiB
const PDF_MAGIC = new Uint8Array([0x25, 0x50, 0x44, 0x46, 0x2d]); // "%PDF-"
const PDF_HEADER_SEARCH_BYTES = 1024;
const RENDER_TIMEOUT_MS = 15_000;

export class BrowserRenderNotConfiguredError extends Error {
    constructor(message = 'Cloudflare Browser Run credentials are not configured') {
        super(message);
        this.name = 'BrowserRenderNotConfiguredError';
    }
}

function escapeHtml(value: string): string {
    return value
        .replaceAll('&', '&amp;')
        .replaceAll('<', '&lt;')
        .replaceAll('>', '&gt;')
        .replaceAll('"', '&quot;')
        .replaceAll("'", '&#39;');
}

function bytesToBase64(bytes: Uint8Array): string {
    const chunkSize = 0x8000;
    const chunks: string[] = [];
    for (let i = 0; i < bytes.length; i += chunkSize) {
        const slice = bytes.subarray(i, i + chunkSize);
        chunks.push(String.fromCharCode(...slice));
    }
    return btoa(chunks.join(''));
}

function toDataUri(asset: InlineCidAsset): string {
    return `data:${asset.mimeType};base64,${bytesToBase64(asset.bytes)}`;
}

function containsPdfMagic(data: Uint8Array): boolean {
    const limit = Math.min(data.length, PDF_HEADER_SEARCH_BYTES) - PDF_MAGIC.length;
    for (let i = 0; i <= limit; i++) {
        let matched = true;
        for (let j = 0; j < PDF_MAGIC.length; j++) {
            if (data[i + j] !== PDF_MAGIC[j]) {
                matched = false;
                break;
            }
        }
        if (matched) {
            return true;
        }
    }
    return false;
}

function sanitizeEmailHtml(rawHtml: string, inlineAssets: InlineCidAsset[]): { html: string; unreferencedImages: InlineCidAsset[] } {
    let cleaned = rawHtml
        // Remove active/embedding elements and their contents
        .replace(/<script\b[\s\S]*?<\/script\s*>/gi, '')
        .replace(/<noscript\b[\s\S]*?<\/noscript\s*>/gi, '')
        .replace(/<iframe\b[\s\S]*?<\/iframe\s*>/gi, '')
        .replace(/<object\b[\s\S]*?<\/object\s*>/gi, '')
        .replace(/<applet\b[\s\S]*?<\/applet\s*>/gi, '')
        // Remove standalone dangerous/external tags
        .replace(/<embed\b[^>]*\/?>/gi, '')
        .replace(/<base\b[^>]*\/?>/gi, '')
        .replace(/<link\b[^>]*\/?>/gi, '')
        .replace(/<meta\b[^>]*http-equiv\s*=\s*["']?refresh["']?[^>]*\/?>/gi, '')
        // Remove inline event handler attributes (on*="...", on*='...', on*=value)
        .replace(/\s+on[a-z0-9_-]+\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/gi, '')
        // Neutralize javascript: and vbscript: URIs in href/src/action attributes
        .replace(
            /(\s(?:href|src|action)\s*=\s*)(["'])\s*(?:javascript|vbscript)\s*:[^"']*\2/gi,
            '$1$2#$2'
        )
        .replace(
            /(\s(?:href|src|action)\s*=\s*)(?:javascript|vbscript)\s*:[^\s>]+/gi,
            '$1"#" '
        );

    const cidMap = new Map<string, InlineCidAsset>();
    for (const asset of inlineAssets) {
        if (asset.cid && !cidMap.has(asset.cid)) {
            cidMap.set(asset.cid, asset);
        }
    }

    const usedAssets = new Set<InlineCidAsset>();
    cleaned = cleaned.replace(
        /(\ssrc\s*=\s*)(["'])\s*cid:([^"']+)\2/gi,
        (match, prefix: string, quote: string, rawCid: string) => {
            const normalized = rawCid.trim().replace(/^<+|>+$/g, '').toLowerCase();
            const asset = cidMap.get(normalized);
            if (!asset) {
                return match;
            }
            usedAssets.add(asset);
            return `${prefix}${quote}${toDataUri(asset)}${quote}`;
        }
    );

    // Strip external http(s):// <img> tags cleanly so blocked network images don't render broken-image icons.
    cleaned = cleaned.replace(/<img\b[^>]*\ssrc\s*=\s*(?:["']\s*https?:\/\/[^"']*["']|https?:\/\/[^\s>]+)[^>]*\/?>/gi, '');

    const unreferencedImages = inlineAssets.filter(
        (asset) =>
            !usedAssets.has(asset) &&
            (asset.mimeType === MIME_TYPE_PNG || asset.mimeType === MIME_TYPE_JPEG)
    );

    return { html: cleaned, unreferencedImages };
}

/**
 * Wraps a sanitized email body (HTML or plain text) and its headers into a standalone
 * printable HTML5 document suitable for Cloudflare Browser Run PDF rendering.
 */
export function buildReceiptHtml(emailBody: RenderableEmailBody): string {
    const headerRows: string[] = [];
    if (emailBody.from) {
        headerRows.push(`<div><strong>Från:</strong> ${escapeHtml(emailBody.from)}</div>`);
    }
    if (emailBody.date) {
        headerRows.push(`<div><strong>Datum:</strong> ${escapeHtml(emailBody.date)}</div>`);
    }
    if (emailBody.subject) {
        headerRows.push(`<div><strong>Ämne:</strong> ${escapeHtml(emailBody.subject)}</div>`);
    }

    const headerHtml = headerRows.length > 0
        ? `<header class="email-receipt-header">${headerRows.join('\n')}</header>`
        : '';

    let bodyHtml: string;
    let extraImages: InlineCidAsset[] = [];

    if (emailBody.html) {
        const sanitized = sanitizeEmailHtml(emailBody.html, emailBody.inlineAssets);
        bodyHtml = sanitized.html;
        extraImages = sanitized.unreferencedImages;
    } else {
        bodyHtml = `<pre class="email-receipt-text">${escapeHtml(emailBody.text ?? '')}</pre>`;
        extraImages = emailBody.inlineAssets.filter(
            (asset) => asset.mimeType === MIME_TYPE_PNG || asset.mimeType === MIME_TYPE_JPEG
        );
    }

    const appendedImagesHtml = extraImages
        .map((asset) => `<img src="${toDataUri(asset)}" alt="" class="email-receipt-inline-img" />`)
        .join('\n');

    return `<!doctype html>
<html lang="sv">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<style>
  html, body {
    margin: 0;
    padding: 0;
    background: #ffffff;
    color: #111827;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
    font-size: 13px;
    line-height: 1.45;
  }
  .email-receipt-header {
    border-bottom: 1px solid #d1d5db;
    padding-bottom: 10px;
    margin-bottom: 16px;
    font-size: 12px;
    color: #374151;
    word-break: break-word;
  }
  .email-receipt-header div + div {
    margin-top: 2px;
  }
  .email-receipt-body {
    width: 100%;
    overflow-wrap: anywhere;
  }
  .email-receipt-body img,
  .email-receipt-body table {
    max-width: 100% !important;
  }
  .email-receipt-body img {
    height: auto;
  }
  .email-receipt-text {
    white-space: pre-wrap;
    word-break: break-word;
    font-family: inherit;
    margin: 0;
  }
  .email-receipt-inline-img {
    max-width: 100%;
    height: auto;
    margin-top: 12px;
    display: block;
  }
</style>
</head>
<body>
${headerHtml}
<main class="email-receipt-body">
${bodyHtml}
${appendedImagesHtml}
</main>
</body>
</html>`;
}

/**
 * Renders a sanitized email body to an A4 PDF via Cloudflare Browser Run REST API.
 * JavaScript execution and outbound HTTP(S) requests are disabled during rendering.
 */
export async function renderEmailBodyToPdf(
    env: Env,
    emailBody: RenderableEmailBody,
    maxPdfBytes: number,
    fetchImpl: typeof fetch = fetch
): Promise<Uint8Array> {
    const accountId = env.CF_ACCOUNT_ID?.trim();
    const apiToken = env.CF_BROWSER_RUN_API_TOKEN?.trim();
    if (!accountId || !apiToken) {
        throw new BrowserRenderNotConfiguredError();
    }

    const html = buildReceiptHtml(emailBody);
    const htmlByteLength = new TextEncoder().encode(html).byteLength;
    if (htmlByteLength > MAX_RENDER_HTML_BYTES) {
        throw new Error(`Rendered email HTML exceeds maximum allowed size (${MAX_RENDER_HTML_BYTES} bytes)`);
    }

    const url = `${DEFAULT_BROWSER_RUN_API_BASE}/accounts/${encodeURIComponent(accountId)}/browser-run/pdf`;
    const response = await fetchImpl(url, {
        method: 'POST',
        headers: {
            Authorization: `Bearer ${apiToken}`,
            'Content-Type': 'application/json',
        },
        body: JSON.stringify({
            html,
            setJavaScriptEnabled: false,
            rejectRequestPattern: ['^https?://'],
            gotoOptions: {
                waitUntil: 'domcontentloaded',
                timeout: RENDER_TIMEOUT_MS,
            },
            pdfOptions: {
                format: 'a4',
                printBackground: true,
                margin: {
                    top: '12mm',
                    right: '12mm',
                    bottom: '12mm',
                    left: '12mm',
                },
            },
        }),
    });

    if (!response.ok) {
        throw new Error(`Cloudflare Browser Run PDF failed with status ${response.status}`);
    }

    const pdfBytes = new Uint8Array(await response.arrayBuffer());
    if (pdfBytes.byteLength === 0) {
        throw new Error('Cloudflare Browser Run returned an empty PDF');
    }
    if (pdfBytes.byteLength > maxPdfBytes) {
        throw new Error(`Rendered PDF exceeds maximum allowed size (${maxPdfBytes} bytes)`);
    }
    if (!containsPdfMagic(pdfBytes)) {
        throw new Error('Cloudflare Browser Run did not return a valid PDF');
    }

    return pdfBytes;
}
