import PostalMime from 'postal-mime';
import {
    AttachmentKind,
    DEFAULT_MAX_PDF_ATTACHMENTS,
    InlineCidAsset,
    MIME_TYPE_JPEG,
    MIME_TYPE_PDF,
    MIME_TYPE_PNG,
    SelectAttachmentResult,
    SelectedAttachment,
} from './types.js';

const PDF_MAGIC = new Uint8Array([0x25, 0x50, 0x44, 0x46, 0x2d]); // "%PDF-"
const PNG_MAGIC = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
const JPEG_MAGIC = new Uint8Array([0xff, 0xd8, 0xff]);
const GIF_MAGIC = new Uint8Array([0x47, 0x49, 0x46, 0x38]); // "GIF8"
const RIFF_MAGIC = new Uint8Array([0x52, 0x49, 0x46, 0x46]); // "RIFF"
const WEBP_MAGIC = new Uint8Array([0x57, 0x45, 0x42, 0x50]); // "WEBP"
const PDF_HEADER_SEARCH_BYTES = 1024;
const MAX_SANITIZED_FILENAME_LENGTH = 120;
const MAX_INLINE_ASSETS_TOTAL_BYTES = 5 * 1024 * 1024; // 5 MiB total for embedded cid: images

interface ClassifiedAttachment {
    claimedKind: AttachmentKind | null;
    magicKind: AttachmentKind | null;
    disposition: string;
    mimeType: string;
    contentId: string;
    filename: string;
    bytes: Uint8Array;
}

function startsWithBytes(data: Uint8Array, prefix: Uint8Array): boolean {
    if (data.length < prefix.length) {
        return false;
    }
    for (let i = 0; i < prefix.length; i++) {
        if (data[i] !== prefix[i]) {
            return false;
        }
    }
    return true;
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

function detectMagicKind(bytes: Uint8Array): AttachmentKind | null {
    if (containsPdfMagic(bytes)) {
        return 'pdf';
    }
    if (startsWithBytes(bytes, PNG_MAGIC)) {
        return 'png';
    }
    if (startsWithBytes(bytes, JPEG_MAGIC)) {
        return 'jpeg';
    }
    return null;
}

function detectSafeInlineImageMime(bytes: Uint8Array): string | null {
    if (startsWithBytes(bytes, PNG_MAGIC)) {
        return MIME_TYPE_PNG;
    }
    if (startsWithBytes(bytes, JPEG_MAGIC)) {
        return MIME_TYPE_JPEG;
    }
    if (startsWithBytes(bytes, GIF_MAGIC)) {
        return 'image/gif';
    }
    if (
        bytes.length >= 12 &&
        startsWithBytes(bytes, RIFF_MAGIC) &&
        startsWithBytes(bytes.subarray(8, 12), WEBP_MAGIC)
    ) {
        return 'image/webp';
    }
    return null;
}

function normalizeContentId(rawCid: string | undefined | null): string {
    if (!rawCid) {
        return '';
    }
    return rawCid.trim().replace(/^<+|>+$/g, '').trim().toLowerCase();
}

function formatAddress(addr: { name?: string; address?: string } | undefined): string {
    if (!addr) {
        return '';
    }
    const name = addr.name?.trim() ?? '';
    const email = addr.address?.trim() ?? '';
    if (name && email) {
        return `${name} <${email}>`;
    }
    return email || name;
}

function detectClaimedKind(mimeType: string, filename: string): AttachmentKind | null {
    const lowerMime = mimeType.toLowerCase().split(';')[0].trim();
    const lowerName = filename.toLowerCase().trim();

    if (lowerMime === MIME_TYPE_PDF || lowerName.endsWith('.pdf')) {
        return 'pdf';
    }
    if (lowerMime === MIME_TYPE_PNG || lowerName.endsWith('.png')) {
        return 'png';
    }
    if (
        lowerMime === MIME_TYPE_JPEG ||
        lowerMime === 'image/jpg' ||
        lowerName.endsWith('.jpg') ||
        lowerName.endsWith('.jpeg')
    ) {
        return 'jpeg';
    }
    return null;
}

function toUint8Array(content: ArrayBuffer | Uint8Array | string): Uint8Array {
    if (content instanceof Uint8Array) {
        return content;
    }
    if (content instanceof ArrayBuffer) {
        return new Uint8Array(content);
    }
    return new TextEncoder().encode(content);
}

function canonicalExtension(kind: AttachmentKind): string {
    switch (kind) {
        case 'pdf':
            return '.pdf';
        case 'png':
            return '.png';
        case 'jpeg':
            return '.jpg';
    }
}

function canonicalMimeType(kind: AttachmentKind): string {
    switch (kind) {
        case 'pdf':
            return MIME_TYPE_PDF;
        case 'png':
            return MIME_TYPE_PNG;
        case 'jpeg':
            return MIME_TYPE_JPEG;
    }
}

/**
 * Produces a safe basename with restricted characters and a canonical extension matching the detected kind.
 */
export function sanitizeFilename(rawName: string | undefined | null, kind: AttachmentKind): string {
    const ext = canonicalExtension(kind);
    let base = (rawName ?? '').replaceAll('\\', '/').trim();
    const lastSlash = base.lastIndexOf('/');
    if (lastSlash >= 0) {
        base = base.slice(lastSlash + 1);
    }

    // Strip any control characters and replace unsafe characters with underscores
    base = base
        .replace(/[\x00-\x1f\x7f]/g, '')
        .replace(/[^a-zA-Z0-9._-]/g, '_')
        .replace(/_+/g, '_')
        .replace(/^\.+/, '');

    // Strip existing extension if it already matches this kind
    const lowerBase = base.toLowerCase();
    if (kind === 'pdf' && lowerBase.endsWith('.pdf')) {
        base = base.slice(0, -4);
    } else if (kind === 'png' && lowerBase.endsWith('.png')) {
        base = base.slice(0, -4);
    } else if (kind === 'jpeg' && lowerBase.endsWith('.jpeg')) {
        base = base.slice(0, -5);
    } else if (kind === 'jpeg' && lowerBase.endsWith('.jpg')) {
        base = base.slice(0, -4);
    }

    base = base.replace(/[._-]+$/, '').replace(/^[._-]+/, '');
    if (!base) {
        base = kind === 'pdf' ? 'receipt' : 'image';
    }

    const maxStemLen = MAX_SANITIZED_FILENAME_LENGTH - ext.length;
    if (base.length > maxStemLen) {
        base = base.slice(0, maxStemLen).replace(/[._-]+$/, '') || 'receipt';
    }

    return `${base}${ext}`;
}

type ValidateSingleResult =
    | { ok: true; attachment: SelectedAttachment }
    | { ok: false; reason: string };

function validateSelected(item: ClassifiedAttachment, expectedKind: AttachmentKind, maxBytes: number): ValidateSingleResult {
    if (item.bytes.byteLength === 0) {
        return { ok: false, reason: 'Attachment is empty' };
    }
    if (item.bytes.byteLength > maxBytes) {
        return { ok: false, reason: `Attachment exceeds maximum allowed size (${maxBytes} bytes)` };
    }
    if (item.magicKind !== expectedKind) {
        return { ok: false, reason: `Attachment content does not match expected ${expectedKind.toUpperCase()} format` };
    }
    if (item.claimedKind !== null && item.claimedKind !== expectedKind) {
        return { ok: false, reason: `Attachment type mismatch: claimed ${item.claimedKind} but detected ${expectedKind}` };
    }

    return {
        ok: true,
        attachment: {
            kind: expectedKind,
            filename: sanitizeFilename(item.filename, expectedKind),
            contentType: canonicalMimeType(expectedKind),
            bytes: item.bytes,
        },
    };
}

/**
 * Parses a raw RFC 5322 email and selects:
 * 1. One or more PDF attachments (up to DEFAULT_MAX_PDF_ATTACHMENTS, ignoring inline/other non-PDF parts), or
 * 2. If there are no PDFs, a single explicit PNG/JPEG attachment (rejecting unsupported explicit attachments), or
 * 3. If there are no PDFs and no explicit attachments, the email HTML/text body (with safe inline cid: images)
 *    for PDF rendering — falling back to a single inline PNG/JPEG only when the body is empty.
 * All other cases are rejected.
 */
export async function selectEmailAttachment(
    rawEmail: ArrayBuffer | Uint8Array,
    maxBytes: number
): Promise<SelectAttachmentResult> {
    // Guard Worker memory against oversized base64-encoded emails (~33% inflation).
    // 1.75x + 1 MiB at default 15 MiB = 27.25 MiB, covering Cloudflare's 25 MiB raw email cap.
    const maxRawEmailBytes = Math.ceil(maxBytes * 1.75) + 1024 * 1024;
    if (rawEmail.byteLength > maxRawEmailBytes) {
        return { ok: false, reason: 'Email exceeds maximum allowed size' };
    }

    let parsed;
    try {
        const parser = new PostalMime();
        parsed = await parser.parse(rawEmail);
    } catch {
        return { ok: false, reason: 'Failed to parse email message' };
    }

    const classified: ClassifiedAttachment[] = (parsed.attachments ?? []).map((att) => {
        const bytes = toUint8Array(att.content);
        const filename = att.filename ?? '';
        const mimeType = att.mimeType ?? '';
        return {
            claimedKind: detectClaimedKind(mimeType, filename),
            magicKind: detectMagicKind(bytes),
            disposition: (att.disposition ?? 'attachment').toLowerCase().trim(),
            mimeType,
            contentId: normalizeContentId(att.contentId),
            filename,
            bytes,
        };
    });

    // Rule 1: PDFs take priority. Any attachment claiming PDF or having PDF magic counts as PDF
    // so a malformed/spoofed PDF is rejected instead of falling back to an inline logo or body.
    const pdfCandidates = classified.filter((c) => c.claimedKind === 'pdf' || c.magicKind === 'pdf');
    if (pdfCandidates.length > DEFAULT_MAX_PDF_ATTACHMENTS) {
        return { ok: false, reason: `Too many PDF attachments (max ${DEFAULT_MAX_PDF_ATTACHMENTS})` };
    }
    if (pdfCandidates.length >= 1) {
        const validatedPdfs: SelectedAttachment[] = [];
        for (const candidate of pdfCandidates) {
            const res = validateSelected(candidate, 'pdf', maxBytes);
            if (!res.ok) {
                return res;
            }
            validatedPdfs.push(res.attachment);
        }
        return { ok: true, source: 'attachments', attachments: validatedPdfs };
    }

    // Extract body and cid: references early so Mailers (e.g. Outlook) that send embedded
    // HTML artwork with Content-ID + Content-Disposition: attachment are treated as inline artwork.
    const html = parsed.html?.trim() || undefined;
    const text = parsed.text?.trim() || undefined;
    const referencedCids = new Set<string>();
    if (html) {
        const cidRefRegex = /\bsrc\s*=\s*(?:["']\s*cid:([^"']+)["']|cid:([^\s>]+))/gi;
        let match: RegExpExecArray | null;
        while ((match = cidRefRegex.exec(html)) !== null) {
            const normalized = normalizeContentId(match[1] ?? match[2]);
            if (normalized) {
                referencedCids.add(normalized);
            }
        }
    }

    const isInlineArtwork = (c: ClassifiedAttachment): boolean =>
        c.disposition === 'inline' || (c.contentId !== '' && referencedCids.has(c.contentId));

    // Rule 2: No PDFs present -> inspect explicit non-inline attachments.
    const isImageCandidate = (c: ClassifiedAttachment): boolean =>
        c.claimedKind === 'png' ||
        c.claimedKind === 'jpeg' ||
        c.magicKind === 'png' ||
        c.magicKind === 'jpeg';

    const explicitAttachments = classified.filter((c) => !isInlineArtwork(c));
    const attachedImages = explicitAttachments.filter(isImageCandidate);
    const unsupportedExplicit = explicitAttachments.filter((c) => !isImageCandidate(c));

    if (unsupportedExplicit.length > 0) {
        return { ok: false, reason: 'Unsupported attachment type; attach PDF file(s) or a single PNG/JPEG' };
    }
    if (attachedImages.length === 1) {
        const candidate = attachedImages[0];
        const kind = candidate.magicKind ?? candidate.claimedKind!;
        const res = validateSelected(candidate, kind, maxBytes);
        return res.ok ? { ok: true, source: 'attachments', attachments: [res.attachment] } : res;
    }
    if (attachedImages.length > 1) {
        return { ok: false, reason: 'Multiple image attachments are not supported' };
    }

    // Rule 3: No PDFs and no explicit attachments -> render email body (preferred over inline logos).
    const inlineParts = classified.filter(isInlineArtwork);

    if (!html && !text) {
        const inlineImages = inlineParts.filter(isImageCandidate);
        if (inlineImages.length === 1) {
            const candidate = inlineImages[0];
            const kind = candidate.magicKind ?? candidate.claimedKind!;
            const res = validateSelected(candidate, kind, maxBytes);
            return res.ok ? { ok: true, source: 'attachments', attachments: [res.attachment] } : res;
        }
        if (inlineImages.length > 1) {
            return { ok: false, reason: 'Multiple inline images are not supported' };
        }
        return { ok: false, reason: 'Email has no supported attachment or receipt body' };
    }

    const inlineAssets: InlineCidAsset[] = [];
    let inlineTotalBytes = 0;
    for (const part of inlineParts) {
        const safeMime = detectSafeInlineImageMime(part.bytes);
        if (!safeMime) {
            continue;
        }
        if (inlineTotalBytes + part.bytes.byteLength > MAX_INLINE_ASSETS_TOTAL_BYTES) {
            continue;
        }
        inlineTotalBytes += part.bytes.byteLength;
        inlineAssets.push({
            cid: part.contentId,
            mimeType: safeMime,
            bytes: part.bytes,
        });
    }

    const subject = parsed.subject?.trim() ?? '';
    return {
        ok: true,
        source: 'email-body',
        emailBody: {
            filename: sanitizeFilename(subject || 'email_receipt', 'pdf'),
            from: formatAddress(parsed.from),
            to: parsed.to?.[0]?.address?.trim() ?? '',
            subject,
            date: parsed.date?.trim() ?? '',
            html,
            text,
            inlineAssets,
        },
    };
}
