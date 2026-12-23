import { describe, it, expect, vi } from 'vitest';
import {
    BrowserRenderNotConfiguredError,
    buildReceiptHtml,
    renderEmailBodyToPdf,
} from './email_renderer.js';
import { Env, RenderableEmailBody } from './types.js';

const PNG_BYTES = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x01, 0x02]);
const JPEG_BYTES = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10]);
const VALID_PDF = new TextEncoder().encode('%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n');

const baseEnv: Env = {
    INCOMING_EMAIL_DOMAIN: 'email.kvittoburken.se',
    CF_ACCOUNT_ID: 'acc-12345',
    CF_BROWSER_RUN_API_TOKEN: 'cf-token-secret',
    S3_ENDPOINT: 'https://s3.nl-ams.scw.cloud',
    S3_REGION: 'nl-ams',
    S3_BUCKET: 'kvittoburken-test',
    S3_ACCESS_KEY_ID: 'AKIAEXAMPLE',
    S3_SECRET_ACCESS_KEY: 'SECRETEXAMPLE',
};

describe('buildReceiptHtml', () => {
    it('escapes headers, strips active content and external imgs, inlines cid:, and appends unreferenced images', () => {
        const body: RenderableEmailBody = {
            filename: 'ticket.pdf',
            from: 'SL <kvitto@sl.se> <script>alert(1)</script>',
            to: '123456@email.kvittoburken.se',
            subject: 'Biljett <b>42</b>',
            date: '2026-12-22',
            html: [
                '<script>evil()</script>',
                '<iframe src="https://evil.test"></iframe>',
                '<link rel="stylesheet" href="https://tracker.test/style.css">',
                '<img src="https://tracker.test/pixel.png" alt="tracker" />',
                '<img src="cid:logo@sl.se" onclick="alert(1)" />',
                '<a href="javascript:alert(1)">Bad Link</a>',
                '<p>Totalt: 42 kr</p>',
            ].join('\n'),
            inlineAssets: [
                { cid: 'logo@sl.se', mimeType: 'image/png', bytes: PNG_BYTES },
                { cid: 'extra-photo', mimeType: 'image/jpeg', bytes: JPEG_BYTES },
            ],
        };

        const html = buildReceiptHtml(body);

        // Headers escaped
        expect(html).toContain('&lt;script&gt;alert(1)&lt;/script&gt;');
        expect(html).toContain('&lt;b&gt;42&lt;/b&gt;');

        // Dangerous tags, handlers, URIs stripped
        expect(html).not.toContain('<script>evil()</script>');
        expect(html).not.toContain('<iframe');
        expect(html).not.toContain('<link ');
        expect(html).not.toContain('onclick=');
        expect(html).not.toContain('javascript:');

        // External artwork/tracking img stripped cleanly (no broken-image icon)
        expect(html).not.toContain('https://tracker.test/pixel.png');

        // Referenced cid: converted to data URI
        expect(html).toContain('data:image/png;base64,');

        // Unreferenced inline JPEG appended
        expect(html).toContain('data:image/jpeg;base64,');
        expect(html).toContain('Totalt: 42 kr');
    });

    it('escapes plain-text emails safely', () => {
        const body: RenderableEmailBody = {
            filename: 'receipt.pdf',
            from: 'bus@example.com',
            to: '123456@email.kvittoburken.se',
            subject: 'Receipt',
            date: '2026-12-22',
            text: 'Total <100 kr> & moms',
            inlineAssets: [],
        };

        const html = buildReceiptHtml(body);
        expect(html).toContain('Total &lt;100 kr&gt; &amp; moms');
        expect(html).toContain('email-receipt-text');
    });
});

describe('renderEmailBodyToPdf', () => {
    const sampleBody: RenderableEmailBody = {
        filename: 'ticket.pdf',
        from: 'kvitto@sl.se',
        to: '123456@email.kvittoburken.se',
        subject: 'Biljett',
        date: '2026-12-22',
        html: '<p>Pris: 42 kr</p>',
        inlineAssets: [],
    };

    it('calls Cloudflare Browser Run /browser-run/pdf with JS and external requests disabled', async () => {
        const fetchMock = vi.fn().mockResolvedValue(new Response(VALID_PDF, { status: 200 }));

        const pdf = await renderEmailBodyToPdf(baseEnv, sampleBody, 15 * 1024 * 1024, fetchMock as any);

        expect(pdf).toEqual(VALID_PDF);
        expect(fetchMock).toHaveBeenCalledTimes(1);

        const [url, init] = fetchMock.mock.calls[0];
        expect(url).toBe('https://api.cloudflare.com/client/v4/accounts/acc-12345/browser-run/pdf');
        expect(init.method).toBe('POST');
        expect(init.headers.Authorization).toBe('Bearer cf-token-secret');

        const payload = JSON.parse(init.body);
        expect(payload.setJavaScriptEnabled).toBe(false);
        expect(payload.rejectRequestPattern).toEqual(['^https?://']);
        expect(payload.pdfOptions.format).toBe('a4');
        expect(payload.html).toContain('Pris: 42 kr');
    });

    it('throws BrowserRenderNotConfiguredError when credentials are missing', async () => {
        const unconfigured: Env = { ...baseEnv, CF_ACCOUNT_ID: undefined, CF_BROWSER_RUN_API_TOKEN: undefined };
        await expect(renderEmailBodyToPdf(unconfigured, sampleBody, 1024)).rejects.toBeInstanceOf(
            BrowserRenderNotConfiguredError
        );
    });

    it('throws on non-200 status, non-PDF response, or oversized PDF', async () => {
        const failFetch = vi.fn().mockResolvedValue(new Response('error', { status: 503 }));
        await expect(renderEmailBodyToPdf(baseEnv, sampleBody, 1024, failFetch as any)).rejects.toThrow('status 503');

        const notPdfFetch = vi.fn().mockResolvedValue(new Response('<html>oops</html>', { status: 200 }));
        await expect(renderEmailBodyToPdf(baseEnv, sampleBody, 1024, notPdfFetch as any)).rejects.toThrow('valid PDF');

        const bigFetch = vi.fn().mockResolvedValue(new Response(VALID_PDF, { status: 200 }));
        await expect(renderEmailBodyToPdf(baseEnv, sampleBody, 10, bigFetch as any)).rejects.toThrow('maximum allowed size');
    });
});
