export const DEFAULT_INCOMING_EMAIL_DOMAIN = 'email.kvittoburken.se';
export const DEFAULT_INCOMING_PREFIX = 'incoming_attachments';
export const DEFAULT_MAX_ATTACHMENT_BYTES = 15 * 1024 * 1024; // 15 MiB
export const DEFAULT_MAX_PDF_ATTACHMENTS = 20;
export const DEFAULT_BROWSER_RUN_API_BASE = 'https://api.cloudflare.com/client/v4';

export const MIME_TYPE_PDF = 'application/pdf';
export const MIME_TYPE_PNG = 'image/png';
export const MIME_TYPE_JPEG = 'image/jpeg';

export type AttachmentKind = 'pdf' | 'png' | 'jpeg';

export interface Env {
    INCOMING_EMAIL_DOMAIN?: string;
    INCOMING_PREFIX?: string;
    MAX_ATTACHMENT_BYTES?: string;
    CF_ACCOUNT_ID?: string;
    CF_BROWSER_RUN_API_TOKEN?: string;
    S3_ENDPOINT: string;
    S3_REGION: string;
    S3_BUCKET: string;
    S3_ACCESS_KEY_ID: string;
    S3_SECRET_ACCESS_KEY: string;
}

export interface SelectedAttachment {
    kind: AttachmentKind;
    filename: string;
    contentType: string;
    bytes: Uint8Array;
}

export interface InlineCidAsset {
    cid: string; // normalized lowercase without angle brackets
    mimeType: string;
    bytes: Uint8Array;
}

export interface RenderableEmailBody {
    filename: string;
    from: string;
    to: string;
    subject: string;
    date: string;
    html?: string;
    text?: string;
    inlineAssets: InlineCidAsset[];
}

export type SelectAttachmentResult =
    | { ok: true; source: 'attachments'; attachments: SelectedAttachment[] }
    | { ok: true; source: 'email-body'; emailBody: RenderableEmailBody }
    | { ok: false; reason: string };

export type PdfValidationResult =
    | { safe: true }
    | { safe: false; reason: string };
