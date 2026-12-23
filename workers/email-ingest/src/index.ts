import { selectEmailAttachment } from './email_parser.js';
import { BrowserRenderNotConfiguredError, renderEmailBodyToPdf } from './email_renderer.js';
import { validatePdfSafety } from './pdf_validator.js';
import { parseRecipientTenantId } from './recipient.js';
import { buildIncomingObjectKey, uploadToS3 } from './s3_uploader.js';
import {
    DEFAULT_INCOMING_EMAIL_DOMAIN,
    DEFAULT_INCOMING_PREFIX,
    DEFAULT_MAX_ATTACHMENT_BYTES,
    Env,
    MIME_TYPE_PDF,
} from './types.js';

function getMaxAttachmentBytes(env: Env): number {
    const raw = env.MAX_ATTACHMENT_BYTES?.trim();
    if (!raw) {
        return DEFAULT_MAX_ATTACHMENT_BYTES;
    }
    const parsed = Number.parseInt(raw, 10);
    if (!Number.isFinite(parsed) || parsed <= 0) {
        return DEFAULT_MAX_ATTACHMENT_BYTES;
    }
    return parsed;
}

type IngestResult =
    | { ok: true }
    | { ok: false; reason: string };

async function ingestEmail(toAddress: string, rawEmail: ArrayBuffer, env: Env): Promise<IngestResult> {
    const expectedDomain = (env.INCOMING_EMAIL_DOMAIN ?? DEFAULT_INCOMING_EMAIL_DOMAIN).trim();
    const incomingPrefix = (env.INCOMING_PREFIX ?? DEFAULT_INCOMING_PREFIX).trim();
    const maxBytes = getMaxAttachmentBytes(env);

    // 1a. Validate recipient address format `<tenant_id>@<domain>` (digits only, no backend lookup).
    const tenantId = parseRecipientTenantId(toAddress, expectedDomain);
    if (!tenantId) {
        console.warn('Rejected email: invalid recipient format');
        return { ok: false, reason: 'Invalid recipient address' };
    }

    // 1b. Read raw email and select PDF file(s), a single explicit PNG/JPEG, or the email body to render.
    const selection = await selectEmailAttachment(rawEmail, maxBytes);
    if (!selection.ok) {
        console.warn('Rejected email: attachment policy violation', { tenantId, reason: selection.reason });
        return { ok: false, reason: selection.reason };
    }

    const itemsToUpload: Array<{ filename: string; contentType: string; bytes: Uint8Array; sourceKind: string }> = [];

    if (selection.source === 'attachments') {
        // 1c. Validate ALL PDFs before uploading anything to S3 (all-or-nothing safety check).
        for (const attachment of selection.attachments) {
            if (attachment.kind === 'pdf') {
                const safety = await validatePdfSafety(attachment.bytes);
                if (!safety.safe) {
                    console.warn('Rejected email: unsafe PDF attachment', { tenantId, filename: attachment.filename, reason: safety.reason });
                    return { ok: false, reason: safety.reason };
                }
            }
            itemsToUpload.push({
                filename: attachment.filename,
                contentType: attachment.contentType,
                bytes: attachment.bytes,
                sourceKind: attachment.kind,
            });
        }
    } else {
        // 1c (fallback). Render attachment-less HTML/text receipt email to A4 PDF via Browser Run.
        let pdfBytes: Uint8Array;
        try {
            pdfBytes = await renderEmailBodyToPdf(env, selection.emailBody, maxBytes);
        } catch (err) {
            if (err instanceof BrowserRenderNotConfiguredError) {
                console.warn('Rejected email: body rendering not configured', { tenantId });
                return {
                    ok: false,
                    reason: 'Email body rendering is not configured; attach PDF file(s) or a single PNG/JPEG',
                };
            }
            throw err;
        }
        const safety = await validatePdfSafety(pdfBytes);
        if (!safety.safe) {
            console.warn('Rejected email: rendered PDF failed safety check', { tenantId, reason: safety.reason });
            return { ok: false, reason: safety.reason };
        }
        itemsToUpload.push({
            filename: selection.emailBody.filename,
            contentType: MIME_TYPE_PDF,
            bytes: pdfBytes,
            sourceKind: 'email-body-pdf',
        });
    }

    // 1d. Upload all validated attachments sequentially with distinct millisecond timestamps
    // so backend idempotency (name, size_bytes, created_at_unix_ms) never collides within one email.
    const baseNowMs = Date.now();
    for (let idx = 0; idx < itemsToUpload.length; idx++) {
        const item = itemsToUpload[idx];
        const key = buildIncomingObjectKey(incomingPrefix, tenantId, item.filename, baseNowMs + idx);
        await uploadToS3(env, key, item.bytes, item.contentType);
        console.log('Ingested incoming email receipt', {
            tenantId,
            kind: item.sourceKind,
            sizeBytes: item.bytes.byteLength,
            key,
        });
    }
    return { ok: true };
}

export default {
    async email(message: ForwardableEmailMessage, env: Env, _ctx: ExecutionContext): Promise<void> {
        const rawEmail = await new Response(message.raw).arrayBuffer();
        const result = await ingestEmail(message.to, rawEmail, env);
        if (!result.ok) {
            message.setReject(result.reason);
        }
    },

    async fetch(request: Request, env: Env, _ctx: ExecutionContext): Promise<Response> {
        if (request.method !== 'POST') {
            return new Response(JSON.stringify({ ok: false, reason: 'Method not allowed' }), {
                status: 405,
                headers: { 'Content-Type': 'application/json' },
            });
        }
        if (new URL(request.url).pathname !== '/internal/ingest') {
            return new Response(JSON.stringify({ ok: false, reason: 'Not found' }), {
                status: 404,
                headers: { 'Content-Type': 'application/json' },
            });
        }
        const toAddress = request.headers.get('X-Email-To')?.trim() ?? '';
        if (!toAddress) {
            return new Response(JSON.stringify({ ok: false, reason: 'Missing X-Email-To header' }), {
                status: 400,
                headers: { 'Content-Type': 'application/json' },
            });
        }

        const rawEmail = await request.arrayBuffer();
        const result = await ingestEmail(toAddress, rawEmail, env);
        if (!result.ok) {
            return new Response(JSON.stringify({ ok: false, reason: result.reason }), {
                status: 422,
                headers: { 'Content-Type': 'application/json' },
            });
        }
        return new Response(JSON.stringify({ ok: true }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
        });
    },
};
