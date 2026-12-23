import { describe, it, expect } from 'vitest';
import { selectEmailAttachment, sanitizeFilename } from './email_parser.js';

const PDF_BYTES = new TextEncoder().encode('%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF\n');
const PNG_BYTES = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d]);
const JPEG_BYTES = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46, 0x49, 0x46]);

function toBase64(bytes: Uint8Array): string {
    let binary = '';
    for (let i = 0; i < bytes.length; i++) {
        binary += String.fromCharCode(bytes[i]);
    }
    return btoa(binary);
}

interface MimePart {
    filename: string;
    contentType: string;
    disposition: 'attachment' | 'inline';
    contentId?: string;
    bytes: Uint8Array;
}

interface BuildEmailOptions {
    subject?: string;
    text?: string;
    html?: string;
    parts?: MimePart[];
}

function buildMimeEmail(partsOrOpts: MimePart[] | BuildEmailOptions): Uint8Array {
    const opts: BuildEmailOptions = Array.isArray(partsOrOpts)
        ? { subject: 'Receipt', text: 'Here is my receipt.', parts: partsOrOpts }
        : partsOrOpts;

    const boundary = '----TestBoundary123';
    const lines = [
        'From: Bussbolaget <kvitto@buss.se>',
        'To: 123456@email.kvittoburken.se',
        `Subject: ${opts.subject ?? 'Receipt'}`,
        'MIME-Version: 1.0',
        `Content-Type: multipart/mixed; boundary="${boundary}"`,
        '',
    ];

    if (opts.text) {
        lines.push(
            `--${boundary}`,
            'Content-Type: text/plain; charset="utf-8"',
            '',
            opts.text
        );
    }

    if (opts.html) {
        lines.push(
            `--${boundary}`,
            'Content-Type: text/html; charset="utf-8"',
            '',
            opts.html
        );
    }

    for (const part of opts.parts ?? []) {
        lines.push(
            `--${boundary}`,
            `Content-Type: ${part.contentType}; name="${part.filename}"`,
            `Content-Disposition: ${part.disposition}; filename="${part.filename}"`,
            ...(part.contentId ? [`Content-ID: <${part.contentId}>`] : []),
            'Content-Transfer-Encoding: base64',
            '',
            toBase64(part.bytes)
        );
    }

    lines.push(`--${boundary}--`, '');
    return new TextEncoder().encode(lines.join('\r\n'));
}

describe('sanitizeFilename', () => {
    it('strips paths, unsafe chars, and normalizes extension', () => {
        expect(sanitizeFilename('../../evil path/kvitto (1).PDF', 'pdf')).toBe('kvitto_1.pdf');
        expect(sanitizeFilename('photo.jpeg', 'jpeg')).toBe('photo.jpg');
        expect(sanitizeFilename('   ', 'pdf')).toBe('receipt.pdf');
    });
});

describe('selectEmailAttachment', () => {
    const maxBytes = 15 * 1024 * 1024;

    it('selects a single PDF even when inline signature PNGs are present', async () => {
        const raw = buildMimeEmail([
            { filename: 'invoice.pdf', contentType: 'application/pdf', disposition: 'attachment', bytes: PDF_BYTES },
            { filename: 'logo1.png', contentType: 'image/png', disposition: 'inline', bytes: PNG_BYTES },
            { filename: 'logo2.png', contentType: 'image/png', disposition: 'inline', bytes: PNG_BYTES },
        ]);

        const res = await selectEmailAttachment(raw, maxBytes);
        expect(res.ok).toBe(true);
        if (res.ok && res.source === 'attachments') {
            expect(res.attachments).toHaveLength(1);
            expect(res.attachments[0].kind).toBe('pdf');
            expect(res.attachments[0].filename).toBe('invoice.pdf');
            expect(res.attachments[0].contentType).toBe('application/pdf');
        } else {
            expect.fail('Expected attachments source');
        }
    });

    it('selects all PDF attachments when multiple PDFs are present and ignores inline PNGs', async () => {
        const raw = buildMimeEmail([
            { filename: 'a.pdf', contentType: 'application/pdf', disposition: 'attachment', bytes: PDF_BYTES },
            { filename: 'sig.png', contentType: 'image/png', disposition: 'inline', bytes: PNG_BYTES },
            { filename: 'b.pdf', contentType: 'application/pdf', disposition: 'attachment', bytes: PDF_BYTES },
        ]);

        const res = await selectEmailAttachment(raw, maxBytes);
        expect(res.ok).toBe(true);
        if (res.ok && res.source === 'attachments') {
            expect(res.attachments.map((a) => a.filename)).toEqual(['a.pdf', 'b.pdf']);
            expect(res.attachments.every((a) => a.kind === 'pdf' && a.contentType === 'application/pdf')).toBe(true);
        } else {
            expect.fail('Expected attachments source');
        }
    });

    it('rejects entire email if any PDF in a multi-PDF email is spoofed or oversized', async () => {
        const spoofedSecond = buildMimeEmail([
            { filename: 'good.pdf', contentType: 'application/pdf', disposition: 'attachment', bytes: PDF_BYTES },
            { filename: 'bad.pdf', contentType: 'application/pdf', disposition: 'attachment', bytes: new TextEncoder().encode('MZ fake') },
        ]);
        expect((await selectEmailAttachment(spoofedSecond, maxBytes)).ok).toBe(false);

        const oversizedSecond = buildMimeEmail([
            { filename: 'good.pdf', contentType: 'application/pdf', disposition: 'attachment', bytes: PDF_BYTES },
            { filename: 'big.pdf', contentType: 'application/pdf', disposition: 'attachment', bytes: new Uint8Array([...PDF_BYTES, ...new Uint8Array(20)]) },
        ]);
        expect((await selectEmailAttachment(oversizedSecond, PDF_BYTES.byteLength + 5)).ok).toBe(false);
    });

    it('selects a single attached JPEG ignoring inline signature PNGs', async () => {
        const raw = buildMimeEmail([
            { filename: 'receipt.jpeg', contentType: 'image/jpeg', disposition: 'attachment', bytes: JPEG_BYTES },
            { filename: 'sig.png', contentType: 'image/png', disposition: 'inline', bytes: PNG_BYTES },
        ]);

        const res = await selectEmailAttachment(raw, maxBytes);
        expect(res.ok).toBe(true);
        if (res.ok && res.source === 'attachments') {
            expect(res.attachments).toHaveLength(1);
            expect(res.attachments[0].kind).toBe('jpeg');
            expect(res.attachments[0].filename).toBe('receipt.jpg');
            expect(res.attachments[0].contentType).toBe('image/jpeg');
        } else {
            expect.fail('Expected attachments source');
        }
    });

    it('renders HTML receipt body instead of picking a single inline logo PNG', async () => {
        const raw = buildMimeEmail({
            subject: 'Biljett Stockholm - Uppsala',
            html: '<div><img src="cid:logo@buss.se"><p>Totalt: 149 kr</p></div>',
            parts: [
                {
                    filename: 'logo.png',
                    contentType: 'image/png',
                    disposition: 'inline',
                    contentId: 'logo@buss.se',
                    bytes: PNG_BYTES,
                },
            ],
        });

        const res = await selectEmailAttachment(raw, maxBytes);
        expect(res.ok).toBe(true);
        if (res.ok && res.source === 'email-body') {
            expect(res.emailBody.filename).toBe('Biljett_Stockholm_-_Uppsala.pdf');
            expect(res.emailBody.inlineAssets).toHaveLength(1);
            expect(res.emailBody.inlineAssets[0].cid).toBe('logo@buss.se');
        } else {
            expect.fail('Expected email-body source');
        }
    });

    it('treats cid:-referenced image with disposition=attachment as inline artwork (Outlook quirk)', async () => {
        const raw = buildMimeEmail({
            subject: 'Kvitto',
            html: '<p>Tack för köpet!</p><img src="cid:brand-logo">',
            parts: [
                {
                    filename: 'brand.png',
                    contentType: 'image/png',
                    disposition: 'attachment',
                    contentId: 'brand-logo',
                    bytes: PNG_BYTES,
                },
            ],
        });

        const res = await selectEmailAttachment(raw, maxBytes);
        expect(res.ok).toBe(true);
        if (res.ok && res.source === 'email-body') {
            expect(res.emailBody.inlineAssets).toHaveLength(1);
            expect(res.emailBody.inlineAssets[0].cid).toBe('brand-logo');
        } else {
            expect.fail('Expected email-body source');
        }
    });

    it('selects plain-text receipt body when there are no attachments', async () => {
        const raw = buildMimeEmail({
            subject: 'Busskvitto',
            text: 'Pris: 99 SEK inkl moms',
        });

        const res = await selectEmailAttachment(raw, maxBytes);
        expect(res.ok).toBe(true);
        if (res.ok && res.source === 'email-body') {
            expect(res.emailBody.text).toContain('99 SEK');
            expect(res.emailBody.filename).toBe('Busskvitto.pdf');
        } else {
            expect.fail('Expected email-body source');
        }
    });

    it('falls back to a single inline PNG when body is empty and there are no explicit attachments', async () => {
        const raw = buildMimeEmail({
            parts: [
                { filename: 'photo.png', contentType: 'image/png', disposition: 'inline', bytes: PNG_BYTES },
            ],
        });

        const res = await selectEmailAttachment(raw, maxBytes);
        expect(res.ok).toBe(true);
        if (res.ok && res.source === 'attachments') {
            expect(res.attachments).toHaveLength(1);
            expect(res.attachments[0].kind).toBe('png');
            expect(res.attachments[0].filename).toBe('photo.png');
        } else {
            expect.fail('Expected attachments source');
        }
    });

    it('rejects multiple attached images and unsupported explicit attachments even with a text body', async () => {
        const twoAttached = buildMimeEmail([
            { filename: '1.png', contentType: 'image/png', disposition: 'attachment', bytes: PNG_BYTES },
            { filename: '2.jpg', contentType: 'image/jpeg', disposition: 'attachment', bytes: JPEG_BYTES },
        ]);
        expect((await selectEmailAttachment(twoAttached, maxBytes)).ok).toBe(false);

        const zipOnly = buildMimeEmail({
            text: 'See attached archive',
            parts: [
                { filename: 'files.zip', contentType: 'application/zip', disposition: 'attachment', bytes: new Uint8Array([0x50, 0x4b, 0x03, 0x04]) },
            ],
        });
        expect((await selectEmailAttachment(zipOnly, maxBytes)).ok).toBe(false);
    });

    it('rejects empty emails with no attachments and no body', async () => {
        const empty = buildMimeEmail({ text: '', html: '', parts: [] });
        expect((await selectEmailAttachment(empty, maxBytes)).ok).toBe(false);
    });

    it('rejects spoofed MIME/extension whose magic bytes do not match', async () => {
        const spoofedPdf = buildMimeEmail([
            { filename: 'invoice.pdf', contentType: 'application/pdf', disposition: 'attachment', bytes: new TextEncoder().encode('MZ fake executable') },
            { filename: 'logo.png', contentType: 'image/png', disposition: 'inline', bytes: PNG_BYTES },
        ]);
        expect((await selectEmailAttachment(spoofedPdf, maxBytes)).ok).toBe(false);

        const spoofedPng = buildMimeEmail([
            { filename: 'pic.png', contentType: 'image/png', disposition: 'attachment', bytes: JPEG_BYTES },
        ]);
        expect((await selectEmailAttachment(spoofedPng, maxBytes)).ok).toBe(false);
    });

    it('rejects attachments exceeding maxBytes', async () => {
        const raw = buildMimeEmail([
            { filename: 'big.pdf', contentType: 'application/pdf', disposition: 'attachment', bytes: PDF_BYTES },
        ]);
        const res = await selectEmailAttachment(raw, 10);
        expect(res.ok).toBe(false);
    });
});
