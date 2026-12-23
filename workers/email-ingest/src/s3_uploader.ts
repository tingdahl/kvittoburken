import { AwsClient } from 'aws4fetch';
import { Env } from './types.js';

/**
 * Builds the deterministic incoming attachment object key:
 * `<prefix>/<tenantId>/<timestampMs>_<uuid>_<filename>`
 */
export function buildIncomingObjectKey(
    prefix: string,
    tenantId: string,
    filename: string,
    nowMs: number = Date.now(),
    uuid: string = crypto.randomUUID()
): string {
    const cleanPrefix = prefix.replace(/^\/+|\/+$/g, '');
    return `${cleanPrefix}/${tenantId}/${nowMs}_${uuid}_${filename}`;
}

function encodeS3Key(key: string): string {
    return key
        .split('/')
        .map((segment) => encodeURIComponent(segment))
        .join('/');
}

/**
 * Uploads raw attachment bytes to S3-compatible object storage using path-style AWS SigV4 PUT.
 */
export async function uploadToS3(
    env: Env,
    key: string,
    bytes: Uint8Array,
    contentType: string,
    fetchImpl: typeof fetch = fetch
): Promise<void> {
    const endpoint = env.S3_ENDPOINT.replace(/\/+$/, '');
    const bucket = encodeURIComponent(env.S3_BUCKET.trim());
    const url = `${endpoint}/${bucket}/${encodeS3Key(key)}`;

    const client = new AwsClient({
        accessKeyId: env.S3_ACCESS_KEY_ID,
        secretAccessKey: env.S3_SECRET_ACCESS_KEY,
        region: env.S3_REGION,
        service: 's3',
    });

    const bodyCopy = new ArrayBuffer(bytes.byteLength);
    new Uint8Array(bodyCopy).set(bytes);

    const signedRequest = await client.sign(url, {
        method: 'PUT',
        headers: {
            'Content-Type': contentType,
        },
        body: bodyCopy,
    });

    const response = await fetchImpl(signedRequest);
    if (!response.ok) {
        const status = response.status;
        throw new Error(`S3 PUT failed with status ${status}`);
    }
}
