# Kvittoburken Email Ingest Worker

Cloudflare Email Worker that accepts emails sent to `<tenant_id>@email.kvittoburken.se`, validates the attachment, scans PDFs for unsafe/encrypted content (while allowing embedded XML invoice metadata such as Factur-X, ZUGFeRD, XRechnung, and Peppol), and uploads raw files directly to S3-compatible object storage under `incoming_attachments/<tenant_id>/`.

No backend container lookup is performed on email arrival so the application server can remain scaled to zero.

## Validation Rules

1. **Recipient**: Must match `<tenant_id>@<INCOMING_EMAIL_DOMAIN>` where `<tenant_id>` is a positive integer within `Number.MAX_SAFE_INTEGER`.
2. **Attachment / body selection** (max 15 MiB):
   - **1 or more PDFs** (up to 20, each <= 15 MiB, all magic-byte & safety verified) → all imported (inline signature images ignored). If any PDF fails validation, the entire email is rejected before uploading.
   - **0 PDFs** and exactly **1 explicit PNG/JPEG attachment** → accepted (unsupported explicit attachments rejected).
   - **0 PDFs**, **0 explicit attachments**, and a non-empty HTML or plain-text body → sanitized (JS, iframes, external requests blocked; inline `cid:` images inlined as `data:` URIs) and rendered to an **A4 PDF** via Cloudflare Browser Run REST API.
   - **0 PDFs**, **0 explicit attachments**, empty body, and exactly **1 inline PNG/JPEG** → accepted.
   - All other cases → rejected.
3. **PDF security scan**:
   - Rejects `/Encrypt`, `/JavaScript`, `/JS`, `/Launch`, `/OpenAction`, `/AA`, `/RichMedia`, `/Flash`, `/Sound`, `/Movie`, `/Rendition`, `/Screen`, `/XFA`, `/SubmitForm`, `/ImportData`, `/ResetForm`, `/GoToR`, `/GoToE` (including hex-obfuscated PDF names and `/FlateDecode` `/ObjStm` compressed object streams).
   - Allows standard XMP `/Metadata` and `/URI` hyperlinks.
   - Allows embedded files **only** when every embedded file has a `.xml` filename, valid XML MIME subtype (if present), and clean UTF-8 XML content (no executable signatures or `<script>`/`javascript:`).

## Configuration & Secrets

Update `[vars]` in `wrangler.toml` for your bucket endpoint/region/name, then configure write-only credentials as Wrangler secrets:

```bash
wrangler secret put S3_ACCESS_KEY_ID
wrangler secret put S3_SECRET_ACCESS_KEY
# Optional (required to render attachment-less HTML/text receipt emails to PDF):
wrangler secret put CF_BROWSER_RUN_API_TOKEN
```

To enable attachment-less email-to-PDF rendering via Cloudflare Browser Run REST API:
- Set `CF_ACCOUNT_ID` in `[vars]` (or environment config).
- Create a Cloudflare API token with **Browser Run - Edit** permission and store it in `CF_BROWSER_RUN_API_TOKEN`.
- Rendering runs with `setJavaScriptEnabled: false` and `rejectRequestPattern: ["^https?://"]` so scripts and external tracking pixels/SSRF targets are blocked.

### Recommended Least-Privilege S3 Policy

Grant the Worker credentials **only** `s3:PutObject` scoped to `incoming_attachments/*` (no read, list, or delete access, and no access to `companies/*`):

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": ["s3:PutObject"],
      "Resource": ["arn:aws:s3:::YOUR_BUCKET_NAME/incoming_attachments/*"]
    }
  ]
}
```

### Recommended 90-Day Bucket Lifecycle Rule

Add an S3 lifecycle expiration rule on the prefix `incoming_attachments/` to expire uncollected objects after **90 days** (so accidental emails to non-existent tenant IDs are automatically purged). The Go backend's scheduled cron maintenance also deletes objects older than 90 days as a fallback.

## Cloudflare Email Routing

In Cloudflare Dashboard → **Email Routing** → **Routing rules**:
- Create a catch-all rule on `email.kvittoburken.se` sending to the `kvittoburken-email-ingest` Worker.

## Local Checks

```bash
npm --prefix workers/email-ingest install
npm --prefix workers/email-ingest run typecheck
npm --prefix workers/email-ingest test
```
