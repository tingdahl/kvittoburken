import { describe, it, expect, vi, afterEach } from 'vitest';
import worker from './index.js';
import { Env } from './types.js';

const baseEnv: Env = {
    INCOMING_EMAIL_DOMAIN: 'email.kvittoburken.se',
    INCOMING_PREFIX: 'incoming_attachments',
    MAX_ATTACHMENT_BYTES: '15728640',
    S3_ENDPOINT: 'https://s3.nl-ams.scw.cloud',
    S3_REGION: 'nl-ams',
    S3_BUCKET: 'kvittoburken-test',
    S3_ACCESS_KEY_ID: 'AKIAEXAMPLE',
    S3_SECRET_ACCESS_KEY: 'SECRETEXAMPLE',
};

function makeMimeWithPdf(pdfContent: string, filename = 'kvitto.pdf'): ReadableStream<Uint8Array> {
    const boundary = '----WorkerTestBoundary';
    const b64 = btoa(pdfContent);
    const mime = [
        'From: vendor@example.com',
        'To: 123456@email.kvittoburken.se',
        'Subject: Invoice',
        'MIME-Version: 1.0',
        `Content-Type: multipart/mixed; boundary="${boundary}"`,
        '',
        `--${boundary}`,
        `Content-Type: application/pdf; name="${filename}"`,
        `Content-Disposition: attachment; filename="${filename}"`,
        'Content-Transfer-Encoding: base64',
        '',
        b64,
        `--${boundary}--`,
        '',
    ].join('\r\n');
    const bytes = new TextEncoder().encode(mime);
    return new ReadableStream({
        start(controller) {
            controller.enqueue(bytes);
            controller.close();
        },
    });
}

describe('email worker handler', () => {
    const originalFetch = globalThis.fetch;

    afterEach(() => {
        globalThis.fetch = originalFetch;
    });

    it('accepts valid email, validates PDF, and uploads with AWS SigV4 PUT to incoming prefix', async () => {
        const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 200 }));
        globalThis.fetch = fetchMock as any;

        const setReject = vi.fn();
        const message = {
            to: '123456@email.kvittoburken.se',
            from: 'vendor@example.com',
            raw: makeMimeWithPdf('%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n', 'Kvitto ICA.pdf'),
            setReject,
        } as unknown as ForwardableEmailMessage;

        await worker.email(message, baseEnv, {} as ExecutionContext);

        expect(setReject).not.toHaveBeenCalled();
        expect(fetchMock).toHaveBeenCalledTimes(1);

        const req = fetchMock.mock.calls[0][0] as Request;
        expect(req.method).toBe('PUT');
        expect(req.url).toMatch(
            /^https:\/\/s3\.nl-ams\.scw\.cloud\/kvittoburken-test\/incoming_attachments\/123456\/\d+_[0-9a-f-]+_Kvitto_ICA\.pdf$/
        );
        expect(req.headers.get('Content-Type')).toBe('application/pdf');
        expect(req.headers.get('Authorization')).toMatch(/^AWS4-HMAC-SHA256 /);
    });

    it('rejects non-numeric recipient without uploading', async () => {
        const fetchMock = vi.fn();
        globalThis.fetch = fetchMock as any;

        const setReject = vi.fn();
        const message = {
            to: 'sales@email.kvittoburken.se',
            from: 'vendor@example.com',
            raw: makeMimeWithPdf('%PDF-1.4\n%%EOF\n'),
            setReject,
        } as unknown as ForwardableEmailMessage;

        await worker.email(message, baseEnv, {} as ExecutionContext);

        expect(setReject).toHaveBeenCalledTimes(1);
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('rejects PDF with JavaScript without uploading', async () => {
        const fetchMock = vi.fn();
        globalThis.fetch = fetchMock as any;

        const setReject = vi.fn();
        const message = {
            to: '123456@email.kvittoburken.se',
            from: 'attacker@example.com',
            raw: makeMimeWithPdf('%PDF-1.4\n1 0 obj << /Type /Catalog /JavaScript (app.alert(1)) >> endobj\n%%EOF\n'),
            setReject,
        } as unknown as ForwardableEmailMessage;

        await worker.email(message, baseEnv, {} as ExecutionContext);

        expect(setReject).toHaveBeenCalledTimes(1);
        expect(fetchMock).not.toHaveBeenCalled();
    });
});

describe('email worker internal fetch handler', () => {
    const originalFetch = globalThis.fetch;

    afterEach(() => {
        globalThis.fetch = originalFetch;
    });

    it('accepts valid PDF via POST /internal/ingest and returns 200', async () => {
        const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 200 }));
        globalThis.fetch = fetchMock as any;

        const rawEmail = await new Response(
            makeMimeWithPdf('%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n', 'kvitto.pdf')
        ).arrayBuffer();
        const request = new Request('https://internal/internal/ingest', {
            method: 'POST',
            headers: { 'X-Email-To': '123456@email.kvittoburken.se' },
            body: rawEmail,
        });

        const response = await worker.fetch(request, baseEnv, {} as ExecutionContext);

        expect(response.status).toBe(200);
        expect(await response.json()).toEqual({ ok: true });
        expect(fetchMock).toHaveBeenCalledTimes(1);
    });

    it('rejects invalid recipient via POST /internal/ingest with 422', async () => {
        const fetchMock = vi.fn();
        globalThis.fetch = fetchMock as any;

        const rawEmail = await new Response(makeMimeWithPdf('%PDF-1.4\n%%EOF\n')).arrayBuffer();
        const request = new Request('https://internal/internal/ingest', {
            method: 'POST',
            headers: { 'X-Email-To': 'sales@email.kvittoburken.se' },
            body: rawEmail,
        });

        const response = await worker.fetch(request, baseEnv, {} as ExecutionContext);

        expect(response.status).toBe(422);
        expect(await response.json()).toEqual({ ok: false, reason: 'Invalid recipient address' });
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('rejects non-POST methods with 405', async () => {
        const request = new Request('https://internal/internal/ingest', {
            method: 'GET',
            headers: { 'X-Email-To': '123456@email.kvittoburken.se' },
        });

        const response = await worker.fetch(request, baseEnv, {} as ExecutionContext);

        expect(response.status).toBe(405);
    });

    it('renders attachment-less HTML receipt email to PDF via Browser Run and uploads to S3', async () => {
        const envWithRender: Env = {
            ...baseEnv,
            CF_ACCOUNT_ID: 'acc-123',
            CF_BROWSER_RUN_API_TOKEN: 'cf-token',
        };
        const renderedPdf = new TextEncoder().encode('%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n');
        const fetchMock = vi.fn()
            .mockResolvedValueOnce(new Response(renderedPdf, { status: 200 }))
            .mockResolvedValueOnce(new Response(null, { status: 200 }));
        globalThis.fetch = fetchMock as any;

        const mime = [
            'From: SL <kvitto@sl.se>',
            'To: 123456@email.kvittoburken.se',
            'Subject: Bussbiljett',
            'MIME-Version: 1.0',
            'Content-Type: text/html; charset="utf-8"',
            '',
            '<div><h1>Kvitto</h1><p>Totalt: 42 kr</p></div>',
            '',
        ].join('\r\n');
        const rawBytes = new TextEncoder().encode(mime);

        const request = new Request('https://internal/internal/ingest', {
            method: 'POST',
            headers: { 'X-Email-To': '123456@email.kvittoburken.se' },
            body: rawBytes,
        });

        const response = await worker.fetch(request, envWithRender, {} as ExecutionContext);

        expect(response.status).toBe(200);
        expect(await response.json()).toEqual({ ok: true });
        expect(fetchMock).toHaveBeenCalledTimes(2);
        expect(fetchMock.mock.calls[0][0]).toBe('https://api.cloudflare.com/client/v4/accounts/acc-123/browser-run/pdf');
        const s3Req = fetchMock.mock.calls[1][0] as Request;
        expect(s3Req.method).toBe('PUT');
        expect(s3Req.url).toMatch(
            /^https:\/\/s3\.nl-ams\.scw\.cloud\/kvittoburken-test\/incoming_attachments\/123456\/\d+_[0-9a-f-]+_Bussbiljett\.pdf$/
        );
        expect(s3Req.headers.get('Content-Type')).toBe('application/pdf');
    });

    it('rejects attachment-less HTML email cleanly when Browser Run is not configured', async () => {
        const fetchMock = vi.fn();
        globalThis.fetch = fetchMock as any;

        const mime = [
            'From: SL <kvitto@sl.se>',
            'To: 123456@email.kvittoburken.se',
            'Subject: Bussbiljett',
            'MIME-Version: 1.0',
            'Content-Type: text/html; charset="utf-8"',
            '',
            '<p>Totalt: 42 kr</p>',
            '',
        ].join('\r\n');

        const setReject = vi.fn();
        const rawBytes = new TextEncoder().encode(mime);
        const message = {
            to: '123456@email.kvittoburken.se',
            from: 'kvitto@sl.se',
            raw: new ReadableStream({
                start(controller) {
                    controller.enqueue(rawBytes);
                    controller.close();
                },
            }),
            setReject,
        } as unknown as ForwardableEmailMessage;

        await worker.email(message, baseEnv, {} as ExecutionContext);

        expect(setReject).toHaveBeenCalledWith('Email body rendering is not configured; attach PDF file(s) or a single PNG/JPEG');
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('imports all valid PDFs in a multi-PDF email with distinct timestamps', async () => {
        const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 200 }));
        globalThis.fetch = fetchMock as any;

        const boundary = '----MultiPdfBoundary';
        const pdf1 = btoa('%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n');
        const pdf2 = btoa('%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n');
        const mime = [
            'From: vendor@example.com',
            'To: 123456@email.kvittoburken.se',
            'Subject: Two Invoices',
            'MIME-Version: 1.0',
            `Content-Type: multipart/mixed; boundary="${boundary}"`,
            '',
            `--${boundary}`,
            'Content-Type: application/pdf; name="first.pdf"',
            'Content-Disposition: attachment; filename="first.pdf"',
            'Content-Transfer-Encoding: base64',
            '',
            pdf1,
            `--${boundary}`,
            'Content-Type: application/pdf; name="second.pdf"',
            'Content-Disposition: attachment; filename="second.pdf"',
            'Content-Transfer-Encoding: base64',
            '',
            pdf2,
            `--${boundary}--`,
            '',
        ].join('\r\n');

        const rawBytes = new TextEncoder().encode(mime);
        const setReject = vi.fn();
        const message = {
            to: '123456@email.kvittoburken.se',
            from: 'vendor@example.com',
            raw: new ReadableStream({
                start(controller) {
                    controller.enqueue(rawBytes);
                    controller.close();
                },
            }),
            setReject,
        } as unknown as ForwardableEmailMessage;

        await worker.email(message, baseEnv, {} as ExecutionContext);

        expect(setReject).not.toHaveBeenCalled();
        expect(fetchMock).toHaveBeenCalledTimes(2);

        const url1 = (fetchMock.mock.calls[0][0] as Request).url;
        const url2 = (fetchMock.mock.calls[1][0] as Request).url;
        const m1 = url1.match(/incoming_attachments\/123456\/(\d+)_[0-9a-f-]+_first\.pdf$/);
        const m2 = url2.match(/incoming_attachments\/123456\/(\d+)_[0-9a-f-]+_second\.pdf$/);
        expect(m1).not.toBeNull();
        expect(m2).not.toBeNull();
        expect(Number(m2![1])).toBe(Number(m1![1]) + 1);
    });

    it('rejects entire multi-PDF email without uploading anything if one PDF is unsafe', async () => {
        const fetchMock = vi.fn();
        globalThis.fetch = fetchMock as any;

        const boundary = '----UnsafeMultiPdfBoundary';
        const goodPdf = btoa('%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n');
        const badPdf = btoa('%PDF-1.4\n1 0 obj << /Type /Catalog /JavaScript (app.alert(1)) >> endobj\n%%EOF\n');
        const mime = [
            'From: vendor@example.com',
            'To: 123456@email.kvittoburken.se',
            'Subject: Mixed Invoices',
            'MIME-Version: 1.0',
            `Content-Type: multipart/mixed; boundary="${boundary}"`,
            '',
            `--${boundary}`,
            'Content-Type: application/pdf; name="good.pdf"',
            'Content-Disposition: attachment; filename="good.pdf"',
            'Content-Transfer-Encoding: base64',
            '',
            goodPdf,
            `--${boundary}`,
            'Content-Type: application/pdf; name="bad.pdf"',
            'Content-Disposition: attachment; filename="bad.pdf"',
            'Content-Transfer-Encoding: base64',
            '',
            badPdf,
            `--${boundary}--`,
            '',
        ].join('\r\n');

        const rawBytes = new TextEncoder().encode(mime);
        const setReject = vi.fn();
        const message = {
            to: '123456@email.kvittoburken.se',
            from: 'vendor@example.com',
            raw: new ReadableStream({
                start(controller) {
                    controller.enqueue(rawBytes);
                    controller.close();
                },
            }),
            setReject,
        } as unknown as ForwardableEmailMessage;

        await worker.email(message, baseEnv, {} as ExecutionContext);

        expect(setReject).toHaveBeenCalledTimes(1);
        expect(fetchMock).not.toHaveBeenCalled();
    });
});
