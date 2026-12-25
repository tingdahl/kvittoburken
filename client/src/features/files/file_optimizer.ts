/**
 * Client-side receipt optimization utilities for images (JPEG/PNG/WebP) and scanned PDFs.
 * Enforces receipt-safe dimensions (preserving tall thermal receipts) and per-type upload limits.
 */

export const MAX_IMAGE_UPLOAD_BYTES = 3 * 1024 * 1024; // 3 MiB
export const MAX_PDF_UPLOAD_BYTES = 15 * 1024 * 1024; // 15 MiB
export const MAX_OTHER_UPLOAD_BYTES = 3 * 1024 * 1024; // 3 MiB

export const IMAGE_SKIP_OPTIMIZE_BYTES = 512 * 1024; // 512 KiB
export const PNG_KEEP_MAX_BYTES = 1024 * 1024; // 1 MiB
export const IMAGE_MAX_SHORT_EDGE = 1600;
export const IMAGE_MAX_LONG_EDGE = 4800;
export const IMAGE_MAX_AREA_PIXELS = 4_500_000;

export const PDF_OPTIMIZE_THRESHOLD_BYTES = Math.round(1.5 * 1024 * 1024); // 1.5 MiB
export const PDF_MAX_PAGES_TO_RASTERIZE = 20;
export const PDF_TARGET_DPI = 180;
export const PDF_REPLACE_RATIO = 0.85;

const IMAGE_QUALITY_LADDER = [0.85, 0.78, 0.70, 0.62];
const IMAGE_SCALE_RETRY_FACTOR = 0.8;
const IMAGE_MAX_SCALE_RETRIES = 2;
const PDF_QUALITY_LADDER = [0.82, 0.72, 0.62];

const IMAGE_EXTENSIONS = ['.png', '.jpg', '.jpeg', '.webp', '.heic'];
const OTHER_ALLOWED_EXTENSIONS = ['.txt', '.csv', '.json'];

export interface TargetDimensions {
    width: number;
    height: number;
}

export interface FileSizeValidationResult {
    valid: boolean;
    errorKey?: string;
    maxBytes: number;
}

export interface JpegPdfPage {
    jpegBytes: Uint8Array;
    pixelWidth: number;
    pixelHeight: number;
    pointWidth: number;
    pointHeight: number;
}

function getLowerExtension(fileName: string): string {
    const lower = fileName.toLowerCase();
    const dot = lower.lastIndexOf('.');
    return dot >= 0 ? lower.slice(dot) : '';
}

export function isImageFile(file: File): boolean {
    const type = (file.type || '').toLowerCase();
    if (type.startsWith('image/')) {
        return true;
    }
    return IMAGE_EXTENSIONS.includes(getLowerExtension(file.name));
}

export function isPdfFile(file: File): boolean {
    const type = (file.type || '').toLowerCase();
    return type === 'application/pdf' || getLowerExtension(file.name) === '.pdf';
}

export function getMaxUploadBytesForFile(file: File): number {
    if (isPdfFile(file)) {
        return MAX_PDF_UPLOAD_BYTES;
    }
    if (isImageFile(file)) {
        return MAX_IMAGE_UPLOAD_BYTES;
    }
    if (OTHER_ALLOWED_EXTENSIONS.includes(getLowerExtension(file.name))) {
        return MAX_OTHER_UPLOAD_BYTES;
    }
    return MAX_OTHER_UPLOAD_BYTES;
}

export function validateFileSizeForUpload(file: File): FileSizeValidationResult {
    const maxBytes = getMaxUploadBytesForFile(file);
    if (file.size <= 0) {
        return { valid: false, errorKey: 'ERROR_INVALID_FILE_SIZE', maxBytes };
    }
    if (file.size > maxBytes) {
        if (isImageFile(file)) {
            return { valid: false, errorKey: 'ERROR_IMAGE_TOO_LARGE', maxBytes };
        }
        if (isPdfFile(file)) {
            return { valid: false, errorKey: 'ERROR_PDF_TOO_LARGE', maxBytes };
        }
        return { valid: false, errorKey: 'ERROR_INVALID_FILE_SIZE', maxBytes };
    }
    return { valid: true, maxBytes };
}

/**
 * Computes receipt-safe target dimensions that cap short edge, long edge, and total pixel area
 * without upscaling or crushing tall thermal-paper receipts.
 */
export function computeTargetImageDimensions(srcWidth: number, srcHeight: number): TargetDimensions {
    if (srcWidth <= 0 || srcHeight <= 0) {
        return { width: Math.max(srcWidth, 1), height: Math.max(srcHeight, 1) };
    }

    const shortEdge = Math.min(srcWidth, srcHeight);
    const longEdge = Math.max(srcWidth, srcHeight);

    let scale = 1;
    if (shortEdge > IMAGE_MAX_SHORT_EDGE) {
        scale = Math.min(scale, IMAGE_MAX_SHORT_EDGE / shortEdge);
    }
    if (longEdge > IMAGE_MAX_LONG_EDGE) {
        scale = Math.min(scale, IMAGE_MAX_LONG_EDGE / longEdge);
    }

    const area = srcWidth * srcHeight;
    if (area > IMAGE_MAX_AREA_PIXELS) {
        scale = Math.min(scale, Math.sqrt(IMAGE_MAX_AREA_PIXELS / area));
    }

    if (scale >= 1) {
        return { width: srcWidth, height: srcHeight };
    }

    return {
        width: Math.max(1, Math.floor(srcWidth * scale + 1e-9)),
        height: Math.max(1, Math.floor(srcHeight * scale + 1e-9)),
    };
}

function replaceExtensionWithJpg(fileName: string): string {
    if (/\.png$/i.test(fileName)) {
        return fileName.replace(/\.png$/i, '.jpg');
    }
    if (/\.webp$/i.test(fileName)) {
        return fileName.replace(/\.webp$/i, '.jpg');
    }
    return fileName;
}

function canvasToBlob(canvas: HTMLCanvasElement, mimeType: string, quality?: number): Promise<Blob | null> {
    return new Promise((resolve) => {
        if (typeof canvas.toBlob !== 'function') {
            resolve(null);
            return;
        }
        canvas.toBlob((blob) => resolve(blob), mimeType, quality);
    });
}

function createRenderedCanvas(
    source: CanvasImageSource,
    dstWidth: number,
    dstHeight: number,
    fillWhite: boolean
): HTMLCanvasElement | null {
    if (typeof document === 'undefined') {
        return null;
    }
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, dstWidth);
    canvas.height = Math.max(1, dstHeight);
    const ctx = canvas.getContext('2d');
    if (!ctx) {
        return null;
    }
    if (fillWhite) {
        ctx.fillStyle = '#FFFFFF';
        ctx.fillRect(0, 0, canvas.width, canvas.height);
    }
    ctx.drawImage(source, 0, 0, canvas.width, canvas.height);
    return canvas;
}

function releaseCanvas(canvas: HTMLCanvasElement | null): void {
    if (canvas) {
        canvas.width = 0;
        canvas.height = 0;
    }
}

interface DecodedImage {
    source: CanvasImageSource;
    width: number;
    height: number;
    close: () => void;
}

async function decodeImageForOptimization(file: Blob): Promise<DecodedImage | null> {
    if (typeof createImageBitmap === 'function') {
        let bitmap: ImageBitmap | null = null;
        try {
            bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' } as ImageBitmapOptions);
        } catch {
            try {
                bitmap = await createImageBitmap(file);
            } catch {
                bitmap = null;
            }
        }

        if (bitmap) {
            const bmp = bitmap;
            return {
                source: bmp,
                width: bmp.width,
                height: bmp.height,
                close: () => {
                    if (typeof bmp.close === 'function') {
                        bmp.close();
                    }
                },
            };
        }
    }

    if (typeof Image !== 'undefined' && typeof URL !== 'undefined' && typeof URL.createObjectURL === 'function') {
        return await new Promise<DecodedImage | null>((resolve) => {
            const img = new Image();
            const objectUrl = URL.createObjectURL(file);
            img.onload = () => {
                URL.revokeObjectURL(objectUrl);
                resolve({
                    source: img,
                    width: img.naturalWidth || img.width,
                    height: img.naturalHeight || img.height,
                    close: () => {},
                });
            };
            img.onerror = () => {
                URL.revokeObjectURL(objectUrl);
                resolve(null);
            };
            img.src = objectUrl;
        });
    }

    return null;
}

async function encodeCanvasWithLadder(
    initialSource: CanvasImageSource,
    initialWidth: number,
    initialHeight: number,
    mimeType: string,
    maxBytes: number,
    fillWhite: boolean
): Promise<{ blob: Blob; mimeType: string } | null> {
    let curW = initialWidth;
    let curH = initialHeight;
    let curSource: CanvasImageSource = initialSource;
    let prevCanvas: HTMLCanvasElement | null = null;
    let lastBlob: Blob | null = null;

    try {
        for (let attempt = 0; attempt <= IMAGE_MAX_SCALE_RETRIES; attempt++) {
            if (attempt > 0) {
                const nextW = Math.max(1, Math.round(curW * IMAGE_SCALE_RETRY_FACTOR));
                const nextH = Math.max(1, Math.round(curH * IMAGE_SCALE_RETRY_FACTOR));
                if (nextW === curW && nextH === curH) {
                    break;
                }
                curW = nextW;
                curH = nextH;
            }

            const canvas = createRenderedCanvas(curSource, curW, curH, fillWhite);
            if (!canvas) {
                return null;
            }

            if (prevCanvas) {
                releaseCanvas(prevCanvas);
            }
            prevCanvas = canvas;
            curSource = canvas;

            for (const q of IMAGE_QUALITY_LADDER) {
                const blob = await canvasToBlob(canvas, mimeType, q);
                if (!blob) {
                    continue;
                }
                lastBlob = blob;
                const actualMime = blob.type || mimeType;
                if (blob.size <= maxBytes) {
                    return { blob, mimeType: actualMime };
                }
            }
        }

        if (!lastBlob) {
            return null;
        }
        return { blob: lastBlob, mimeType: lastBlob.type || mimeType };
    } finally {
        releaseCanvas(prevCanvas);
    }
}

/**
 * Optimizes JPEG, PNG, and WebP receipt images on the client before upload.
 * HEIC and non-image files are returned untouched.
 */
export async function optimizeImageFile(file: File): Promise<File> {
    const ext = getLowerExtension(file.name);
    const type = (file.type || '').toLowerCase();
    const isJpeg = type === 'image/jpeg' || type === 'image/jpg' || ext === '.jpg' || ext === '.jpeg';
    const isPng = type === 'image/png' || ext === '.png';
    const isWebp = type === 'image/webp' || ext === '.webp';

    if (!isJpeg && !isPng && !isWebp) {
        return file;
    }

    const decoded = await decodeImageForOptimization(file);
    if (!decoded || decoded.width <= 0 || decoded.height <= 0) {
        return file;
    }

    try {
        const target = computeTargetImageDimensions(decoded.width, decoded.height);
        const needsResize = target.width !== decoded.width || target.height !== decoded.height;

        // Skip re-encoding small files already within dimension bounds.
        if (file.size <= IMAGE_SKIP_OPTIMIZE_BYTES && !needsResize) {
            return file;
        }

        if (isPng) {
            // Try lossless PNG if resized or compact
            if (needsResize) {
                const pngCanvas = createRenderedCanvas(decoded.source, target.width, target.height, false);
                if (pngCanvas) {
                    const pngBlob = await canvasToBlob(pngCanvas, 'image/png');
                    releaseCanvas(pngCanvas);
                    if (
                        pngBlob &&
                        pngBlob.size <= PNG_KEEP_MAX_BYTES &&
                        pngBlob.size < file.size &&
                        pngBlob.size <= MAX_IMAGE_UPLOAD_BYTES
                    ) {
                        return new File([pngBlob], file.name, {
                            type: 'image/png',
                            lastModified: file.lastModified,
                        });
                    }
                }
            }

            // Convert oversized PNG to JPEG on a white background
            const result = await encodeCanvasWithLadder(
                decoded.source,
                target.width,
                target.height,
                'image/jpeg',
                MAX_IMAGE_UPLOAD_BYTES,
                true
            );
            if (!result) {
                return file;
            }
            if (file.size <= MAX_IMAGE_UPLOAD_BYTES && result.blob.size >= file.size) {
                return file;
            }
            return new File([result.blob], replaceExtensionWithJpg(file.name), {
                type: 'image/jpeg',
                lastModified: file.lastModified,
            });
        }

        // JPEG or WebP path
        const preferredMime = isWebp ? 'image/webp' : 'image/jpeg';
        let result = await encodeCanvasWithLadder(
            decoded.source,
            target.width,
            target.height,
            preferredMime,
            MAX_IMAGE_UPLOAD_BYTES,
            true
        );

        // If WebP encoder fell back or returned unexpectedly large blob, retry as JPEG
        if ((!result || (isWebp && result.blob.size > MAX_IMAGE_UPLOAD_BYTES)) && isWebp) {
            result = await encodeCanvasWithLadder(
                decoded.source,
                target.width,
                target.height,
                'image/jpeg',
                MAX_IMAGE_UPLOAD_BYTES,
                true
            );
        }

        if (!result) {
            return file;
        }
        if (file.size <= MAX_IMAGE_UPLOAD_BYTES && result.blob.size >= file.size) {
            return file;
        }

        const outMime = result.mimeType || preferredMime;
        const outName = outMime === 'image/jpeg' && isWebp ? replaceExtensionWithJpg(file.name) : file.name;
        return new File([result.blob], outName, {
            type: outMime,
            lastModified: file.lastModified,
        });
    } catch (e) {
        console.warn('Image optimization failed, uploading original file:', e);
        return file;
    } finally {
        decoded.close();
    }
}

function containsAsciiToken(bytes: Uint8Array, token: string): boolean {
    const tokenLen = token.length;
    if (tokenLen === 0 || bytes.length < tokenLen) {
        return false;
    }
    const first = token.charCodeAt(0);
    const limit = bytes.length - tokenLen;
    for (let i = 0; i <= limit; i++) {
        if (bytes[i] !== first) {
            continue;
        }
        let matched = true;
        for (let j = 1; j < tokenLen; j++) {
            if (bytes[i + j] !== token.charCodeAt(j)) {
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

/**
 * Detects whether a PDF appears to contain a digital signature dictionary so we never invalidate it.
 */
export function isDigitallySignedPdf(bytes: Uint8Array): boolean {
    return (
        containsAsciiToken(bytes, '/ByteRange') &&
        (containsAsciiToken(bytes, '/Sig') || containsAsciiToken(bytes, '/SubFilter'))
    );
}

/**
 * Builds a minimal valid PDF 1.4 document embedding raw JPEG byte streams directly with /DCTDecode.
 */
export function buildJpegPdf(pages: JpegPdfPage[]): Uint8Array {
    const encoder = new TextEncoder();
    const chunks: Uint8Array[] = [];
    const offsets: number[] = [0]; // index 0 reserved for free object 0
    let currentOffset = 0;

    const pushBytes = (data: Uint8Array) => {
        chunks.push(data);
        currentOffset += data.byteLength;
    };
    const pushStr = (s: string) => {
        pushBytes(encoder.encode(s));
    };

    const startObj = (id: number) => {
        offsets[id] = currentOffset;
        pushStr(`${id} 0 obj\n`);
    };
    const endObj = () => {
        pushStr('\nendobj\n');
    };

    // Binary header comment ensures tools treat file as binary
    pushStr('%PDF-1.4\n');
    pushBytes(new Uint8Array([0x25, 0xE2, 0xE3, 0xCF, 0xD3, 0x0A]));

    // Object numbering:
    // 1 = Catalog
    // 2 = Pages
    // For each page i (0-based):
    //   pageObjId    = 3 + i*3
    //   contentObjId = 4 + i*3
    //   imageObjId   = 5 + i*3
    const pageObjIds = pages.map((_, i) => 3 + i * 3);

    startObj(1);
    pushStr('<< /Type /Catalog /Pages 2 0 R >>');
    endObj();

    startObj(2);
    pushStr(`<< /Type /Pages /Count ${pages.length} /Kids [${pageObjIds.map(id => `${id} 0 R`).join(' ')}] >>`);
    endObj();

    for (let i = 0; i < pages.length; i++) {
        const p = pages[i];
        const pageObjId = 3 + i * 3;
        const contentObjId = 4 + i * 3;
        const imageObjId = 5 + i * 3;
        const ptW = p.pointWidth.toFixed(2);
        const ptH = p.pointHeight.toFixed(2);

        startObj(pageObjId);
        pushStr(
            `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${ptW} ${ptH}] ` +
            `/Resources << /XObject << /Im0 ${imageObjId} 0 R >> >> /Contents ${contentObjId} 0 R >>`
        );
        endObj();

        const contentStream = `q\n${ptW} 0 0 ${ptH} 0 0 cm\n/Im0 Do\nQ\n`;
        const contentBytes = encoder.encode(contentStream);
        startObj(contentObjId);
        pushStr(`<< /Length ${contentBytes.byteLength} >>\nstream\n`);
        pushBytes(contentBytes);
        pushStr('endstream');
        endObj();

        startObj(imageObjId);
        pushStr(
            `<< /Type /XObject /Subtype /Image /Width ${p.pixelWidth} /Height ${p.pixelHeight} ` +
            `/ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${p.jpegBytes.byteLength} >>\nstream\n`
        );
        pushBytes(p.jpegBytes);
        pushStr('\nendstream');
        endObj();
    }

    const totalObjects = 2 + pages.length * 3 + 1;
    const xrefOffset = currentOffset;
    pushStr(`xref\n0 ${totalObjects}\n`);
    pushStr('0000000000 65535 f \n');
    for (let id = 1; id < totalObjects; id++) {
        const offStr = String(offsets[id]).padStart(10, '0');
        pushStr(`${offStr} 00000 n \n`);
    }

    pushStr(`trailer\n<< /Size ${totalObjects} /Root 1 0 R >>\nstartxref\n${xrefOffset}\n%%EOF\n`);

    const output = new Uint8Array(currentOffset);
    let pos = 0;
    for (const chunk of chunks) {
        output.set(chunk, pos);
        pos += chunk.byteLength;
    }
    return output;
}

function getRasterImageOps(pdfjsLib: any): Set<number> {
    const ops = pdfjsLib.OPS || {};
    const result = new Set<number>();
    const names = [
        'paintImageXObject',
        'paintImageXObjectRepeat',
        'paintInlineImageXObject',
        'paintImageMaskXObject',
        'paintJpegXObject',
    ];
    for (const name of names) {
        const code = ops[name];
        if (typeof code === 'number') {
            result.add(code);
        }
    }
    return result;
}

async function isPageScanned(page: any, pdfjsLib: any): Promise<boolean> {
    const imageOps = getRasterImageOps(pdfjsLib);
    const setTextRenderingModeOp = pdfjsLib.OPS?.setTextRenderingMode;

    const opList = await page.getOperatorList();
    const fnArray: number[] = opList?.fnArray || [];
    const argsArray: any[] = opList?.argsArray || [];

    let hasRasterImage = false;
    let usesInvisibleOcrText = false;

    for (let i = 0; i < fnArray.length; i++) {
        const fn = fnArray[i];
        if (imageOps.has(fn)) {
            hasRasterImage = true;
        }
        if (typeof setTextRenderingModeOp === 'number' && fn === setTextRenderingModeOp) {
            const mode = argsArray[i]?.[0];
            if (mode === 3) {
                usesInvisibleOcrText = true;
            }
        }
    }

    if (!hasRasterImage) {
        return false;
    }

    let textLen = 0;
    try {
        const textContent = await page.getTextContent();
        const items: any[] = textContent?.items || [];
        for (const item of items) {
            if (typeof item?.str === 'string') {
                textLen += item.str.replace(/\s+/g, '').length;
            }
        }
    } catch {
        // If text extraction fails on a page that paints images, treat as scanned
        return true;
    }

    return textLen < 40 || usesInvisibleOcrText;
}

/**
 * Optimizes oversized scanned PDFs by re-rendering pages to receipt-safe JPEGs inside a clean PDF.
 * Native vector PDFs, digitally signed PDFs, and PDFs under 1.5 MiB are returned untouched.
 */
export async function optimizePdfFile(file: File): Promise<File> {
    if (!isPdfFile(file) || file.size <= PDF_OPTIMIZE_THRESHOLD_BYTES) {
        return file;
    }

    let pdfDoc: any = null;
    let loadingTask: any = null;
    try {
        const arrayBuffer = await file.arrayBuffer();
        const rawBytes = new Uint8Array(arrayBuffer);

        if (isDigitallySignedPdf(rawBytes)) {
            return file;
        }

        const pdfjsLib = await import('pdfjs-dist');
        const isNode = typeof (globalThis as any).process !== 'undefined' && Boolean((globalThis as any).process?.versions?.node);
        if (!isNode && typeof window !== 'undefined' && pdfjsLib.GlobalWorkerOptions) {
            const assetsBase = typeof (window as any).__ASSETS_BASE_URL__ !== 'undefined' ? (window as any).__ASSETS_BASE_URL__ : '';
            pdfjsLib.GlobalWorkerOptions.workerSrc = `${assetsBase}/vendor/pdfjs/pdf.worker.min.mjs`;
        }

        const getDoc = pdfjsLib.getDocument || (pdfjsLib as any).default?.getDocument;
        if (typeof getDoc !== 'function') {
            return file;
        }

        loadingTask = getDoc({
            data: rawBytes.slice(),
            disableFontFace: true,
            useSystemFonts: false,
        });

        pdfDoc = await loadingTask.promise;
        const numPages: number = pdfDoc.numPages;
        if (numPages < 1 || numPages > PDF_MAX_PAGES_TO_RASTERIZE) {
            return file;
        }

        let scannedCount = 0;
        for (let pageNum = 1; pageNum <= numPages; pageNum++) {
            const page = await pdfDoc.getPage(pageNum);
            const scanned = await isPageScanned(page, pdfjsLib);
            if (typeof page.cleanup === 'function') {
                page.cleanup();
            }
            if (scanned) {
                scannedCount++;
            }
        }

        const requiredScanned = numPages <= 2 ? numPages : Math.ceil(numPages * 0.8);
        if (scannedCount < requiredScanned) {
            return file;
        }

        let bestPdfBytes: Uint8Array | null = null;
        for (const quality of PDF_QUALITY_LADDER) {
            const renderedPages: JpegPdfPage[] = [];

            for (let pageNum = 1; pageNum <= numPages; pageNum++) {
                const page = await pdfDoc.getPage(pageNum);
                let canvas: HTMLCanvasElement | null = null;
                try {
                    const baseViewport = page.getViewport({ scale: 1.0 });
                    const dpiScale = PDF_TARGET_DPI / 72;
                    const desiredW = Math.max(1, Math.round(baseViewport.width * dpiScale));
                    const desiredH = Math.max(1, Math.round(baseViewport.height * dpiScale));
                    const target = computeTargetImageDimensions(desiredW, desiredH);
                    const renderScale = Math.min(
                        target.width / baseViewport.width,
                        target.height / baseViewport.height
                    );
                    const viewport = page.getViewport({ scale: Math.max(renderScale, 0.1) });

                    canvas = document.createElement('canvas');
                    canvas.width = Math.max(1, Math.round(viewport.width));
                    canvas.height = Math.max(1, Math.round(viewport.height));
                    const ctx = canvas.getContext('2d');
                    if (!ctx) {
                        return file;
                    }

                    ctx.fillStyle = '#FFFFFF';
                    ctx.fillRect(0, 0, canvas.width, canvas.height);

                    await page.render({
                        canvasContext: ctx,
                        canvas: canvas,
                        viewport: viewport,
                    }).promise;

                    const jpegBlob = await canvasToBlob(canvas, 'image/jpeg', quality);
                    if (!jpegBlob) {
                        return file;
                    }
                    const jpegBytes = new Uint8Array(await jpegBlob.arrayBuffer());
                    renderedPages.push({
                        jpegBytes,
                        pixelWidth: canvas.width,
                        pixelHeight: canvas.height,
                        pointWidth: baseViewport.width,
                        pointHeight: baseViewport.height,
                    });
                } finally {
                    releaseCanvas(canvas);
                    if (typeof page.cleanup === 'function') {
                        page.cleanup();
                    }
                }
            }

            const candidatePdf = buildJpegPdf(renderedPages);
            bestPdfBytes = candidatePdf;
            if (candidatePdf.byteLength <= MAX_PDF_UPLOAD_BYTES) {
                break;
            }
        }

        if (!bestPdfBytes) {
            return file;
        }

        const significantlySmaller = bestPdfBytes.byteLength < file.size * PDF_REPLACE_RATIO;
        const bringsOverLimitIntoCompliance =
            file.size > MAX_PDF_UPLOAD_BYTES && bestPdfBytes.byteLength <= MAX_PDF_UPLOAD_BYTES;

        if (!significantlySmaller && !bringsOverLimitIntoCompliance) {
            return file;
        }

        const pdfCopy = new ArrayBuffer(bestPdfBytes.byteLength);
        new Uint8Array(pdfCopy).set(bestPdfBytes);
        return new File([pdfCopy], file.name, {
            type: 'application/pdf',
            lastModified: file.lastModified,
        });
    } catch (e) {
        console.warn('PDF optimization failed, uploading original file:', e);
        return file;
    } finally {
        if (pdfDoc && typeof pdfDoc.cleanup === 'function') {
            try {
                await pdfDoc.cleanup();
            } catch {
                // ignore cleanup errors
            }
        }
        if (loadingTask && typeof loadingTask.destroy === 'function') {
            try {
                await loadingTask.destroy();
            } catch {
                // ignore destroy errors
            }
        }
    }
}

/**
 * Main entry point to optimize a receipt image or scanned PDF before uploading.
 */
export async function optimizeReceiptFileForUpload(file: File): Promise<File> {
    if (isImageFile(file)) {
        return await optimizeImageFile(file);
    }
    if (isPdfFile(file)) {
        return await optimizePdfFile(file);
    }
    return file;
}
