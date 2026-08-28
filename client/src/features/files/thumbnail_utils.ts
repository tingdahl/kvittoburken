/**
 * Client-side thumbnail generation utilities using Canvas, PDF.js, and OpenXML extraction.
 */

// Polyfills for browser engines or runtime environments missing newer standard APIs
if (typeof (Map.prototype as any).getOrInsertComputed === 'undefined') {
    (Map.prototype as any).getOrInsertComputed = function (key: any, callbackFn: (key: any) => any) {
        if (this.has(key)) {
            return this.get(key);
        }
        const value = callbackFn(key);
        this.set(key, value);
        return value;
    };
}
if (typeof (Map.prototype as any).getOrInsert === 'undefined') {
    (Map.prototype as any).getOrInsert = function (key: any, defaultValue: any) {
        if (this.has(key)) {
            return this.get(key);
        }
        this.set(key, defaultValue);
        return defaultValue;
    };
}
if (typeof (Uint8Array.prototype as any).toHex === 'undefined') {
    (Uint8Array.prototype as any).toHex = function () {
        const u8 = this as unknown as Uint8Array;
        return Array.from(u8).map((b: number) => Number(b).toString(16).padStart(2, '0')).join('');
    };
}

/**
 * Converts a Canvas to Uint8Array containing WebP or JPEG image data.
 */
async function canvasToThumbnailBytes(canvas: HTMLCanvasElement): Promise<Uint8Array | null> {
    try {
        const blob = await new Promise<Blob | null>((resolve) => {
            // Prefer WebP, fallback to JPEG
            canvas.toBlob((b) => {
                if (b) resolve(b);
                else canvas.toBlob(resolve, 'image/jpeg', 0.8);
            }, 'image/webp', 0.8);
        });

        if (!blob) return null;

        const arrayBuffer = await blob.arrayBuffer();
        return new Uint8Array(arrayBuffer);
    } catch (e) {
        console.warn("Failed to convert canvas to thumbnail bytes:", e);
        return null;
    }
}

/**
 * Scales an ImageBitmap or HTMLImageElement and renders it onto a canvas of maxDimension.
 */
function renderScaledImageToCanvas(
    img: ImageBitmap | HTMLImageElement,
    srcWidth: number,
    srcHeight: number,
    maxDimension: number
): HTMLCanvasElement | null {
    let width = srcWidth;
    let height = srcHeight;

    if (width > maxDimension || height > maxDimension) {
        if (width > height) {
            height = Math.round((height * maxDimension) / width);
            width = maxDimension;
        } else {
            width = Math.round((width * maxDimension) / height);
            height = maxDimension;
        }
    }

    const canvas = document.createElement('canvas');
    canvas.width = Math.max(width, 1);
    canvas.height = Math.max(height, 1);

    const ctx = canvas.getContext('2d');
    if (!ctx) return null;

    ctx.drawImage(img as CanvasImageSource, 0, 0, width, height);
    return canvas;
}

/**
 * Generates a micro-thumbnail for standard image files.
 */
export async function generateImageThumbnail(file: Blob, maxDimension: number = 128): Promise<Uint8Array | null> {
    try {
        if (typeof createImageBitmap === 'function') {
            const bitmap = await createImageBitmap(file);
            const canvas = renderScaledImageToCanvas(bitmap, bitmap.width, bitmap.height, maxDimension);
            if (typeof bitmap.close === 'function') {
                bitmap.close();
            }
            return canvas ? await canvasToThumbnailBytes(canvas) : null;
        } else if (typeof document !== 'undefined') {
            return await new Promise<Uint8Array | null>((resolve) => {
                const img = new Image();
                const objectUrl = URL.createObjectURL(file);
                img.onload = async () => {
                    URL.revokeObjectURL(objectUrl);
                    const canvas = renderScaledImageToCanvas(img, img.naturalWidth || img.width, img.naturalHeight || img.height, maxDimension);
                    resolve(canvas ? await canvasToThumbnailBytes(canvas) : null);
                };
                img.onerror = () => {
                    URL.revokeObjectURL(objectUrl);
                    resolve(null);
                };
                img.src = objectUrl;
            });
        }
        return null;
    } catch (e) {
        console.warn("Failed to generate image thumbnail:", e);
        return null;
    }
}

/**
 * Generates a micro-thumbnail for PDF files by rendering the first page using PDF.js.
 */
export async function generatePdfThumbnail(file: Blob, maxDimension: number = 128): Promise<Uint8Array | null> {
    try {
        const arrayBuffer = await file.arrayBuffer();
        const pdfjsLib = await import('pdfjs-dist');

        // Configure local worker if available in browser runtime
        const isNode = typeof (globalThis as any).process !== 'undefined' && Boolean((globalThis as any).process?.versions?.node);
        if (!isNode && typeof window !== 'undefined' && pdfjsLib.GlobalWorkerOptions) {
            const assetsBase = typeof (window as any).__ASSETS_BASE_URL__ !== 'undefined' ? (window as any).__ASSETS_BASE_URL__ : '';
            pdfjsLib.GlobalWorkerOptions.workerSrc = `${assetsBase}/vendor/pdfjs/pdf.worker.min.mjs`;
        }

        const getDoc = pdfjsLib.getDocument || (pdfjsLib as any).default?.getDocument;
        if (typeof getDoc !== 'function') {
            return null;
        }

        const loadingTask = getDoc({
            data: new Uint8Array(arrayBuffer),
            disableFontFace: true,
            useSystemFonts: false,
        });

        const pdfDoc = await loadingTask.promise;
        if (pdfDoc.numPages < 1) {
            return null;
        }

        const page = await pdfDoc.getPage(1);
        const unscaledViewport = page.getViewport({ scale: 1.0 });

        // Calculate scale to fit inside maxDimension x maxDimension
        const widthScale = maxDimension / unscaledViewport.width;
        const heightScale = maxDimension / unscaledViewport.height;
        const scale = Math.min(widthScale, heightScale);

        const viewport = page.getViewport({ scale: Math.max(scale, 0.05) });

        const canvas = document.createElement('canvas');
        canvas.width = Math.max(Math.round(viewport.width), 1);
        canvas.height = Math.max(Math.round(viewport.height), 1);

        const ctx = canvas.getContext('2d');
        if (!ctx) return null;

        await page.render({
            canvasContext: ctx,
            canvas: canvas,
            viewport: viewport,
        }).promise;

        return await canvasToThumbnailBytes(canvas);
    } catch (e) {
        console.warn("Failed to generate PDF thumbnail:", e);
        return null;
    }
}

/**
 * Extracts a pre-rendered thumbnail or first embedded image from a DOCX (OpenXML ZIP) file.
 */
export async function generateDocxThumbnail(file: Blob, maxDimension: number = 128): Promise<Uint8Array | null> {
    try {
        const arrayBuffer = await file.arrayBuffer();
        const view = new DataView(arrayBuffer);
        const bytes = new Uint8Array(arrayBuffer);
        const len = bytes.length;

        // Search for local file headers in zip: magic 0x04034b50 (PK\x03\x04)
        let offset = 0;
        while (offset + 30 < len) {
            if (view.getUint32(offset, true) !== 0x04034b50) {
                // Not a local header signature, step forward
                offset++;
                continue;
            }

            const method = view.getUint16(offset + 8, true);
            const compressedSize = view.getUint32(offset + 18, true);
            const fileNameLen = view.getUint16(offset + 26, true);
            const extraFieldLen = view.getUint16(offset + 28, true);

            const fileNameStart = offset + 30;
            const dataStart = fileNameStart + fileNameLen + extraFieldLen;

            if (fileNameStart + fileNameLen > len) break;

            const fileNameBytes = bytes.slice(fileNameStart, fileNameStart + fileNameLen);
            const fileName = String.fromCharCode(...fileNameBytes);

            const isThumbnail = fileName.startsWith('docProps/thumbnail.') ||
                fileName.startsWith('word/media/image1.');

            if (isThumbnail && (fileName.endsWith('.jpeg') || fileName.endsWith('.jpg') || fileName.endsWith('.png'))) {
                const compressedData = bytes.slice(dataStart, dataStart + compressedSize);
                let rawImageData: Uint8Array | null = null;

                if (method === 0) {
                    // Stored (no compression)
                    rawImageData = compressedData;
                } else if (method === 8 && typeof DecompressionStream !== 'undefined') {
                    // Deflate compression
                    const ds = new DecompressionStream('deflate-raw');
                    const writer = ds.writable.getWriter();
                    writer.write(compressedData);
                    writer.close();
                    const decompressedBuffer = await new Response(ds.readable).arrayBuffer();
                    rawImageData = new Uint8Array(decompressedBuffer);
                }

                if (rawImageData && rawImageData.length > 0) {
                    const mimeType = fileName.endsWith('.png') ? 'image/png' : 'image/jpeg';
                    const imgBlob = new Blob([rawImageData as BlobPart], { type: mimeType });
                    const thumb = await generateImageThumbnail(imgBlob, maxDimension);
                    if (thumb) return thumb;
                }
            }

            // Move to next entry
            offset = dataStart + compressedSize;
        }

        return null;
    } catch (e) {
        console.warn("Failed to generate DOCX thumbnail:", e);
        return null;
    }
}

/**
 * Main dispatcher to generate a micro-thumbnail for various document and image formats.
 */
export async function generateMicroThumbnail(file: File | Blob, maxDimension: number = 128): Promise<Uint8Array | null> {
    const type = file.type ? file.type.toLowerCase() : '';
    const name = ('name' in file && typeof file.name === 'string') ? file.name.toLowerCase() : '';

    // 1. Standard Images
    if (type.startsWith('image/') || /\.(jpe?g|png|webp|gif|bmp)$/i.test(name)) {
        return await generateImageThumbnail(file, maxDimension);
    }

    // 2. PDF Documents
    if (type === 'application/pdf' || name.endsWith('.pdf')) {
        return await generatePdfThumbnail(file, maxDimension);
    }

    // 3. Word Documents (DOCX)
    if (
        type === 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' ||
        name.endsWith('.docx')
    ) {
        return await generateDocxThumbnail(file, maxDimension);
    }

    return null;
}

/**
 * Converts thumbnail byte buffer into a data URL for <img> src tags.
 */
export function thumbnailToDataUrl(thumbnailBytes: Uint8Array | number[] | null | undefined): string | null {
    if (!thumbnailBytes || (thumbnailBytes as any).length === 0) {
        return null;
    }

    const uint8 = thumbnailBytes instanceof Uint8Array ? thumbnailBytes : new Uint8Array(thumbnailBytes);
    let binary = '';
    const len = uint8.byteLength;
    for (let i = 0; i < len; i++) {
        binary += String.fromCharCode(uint8[i]);
    }
    const base64 = btoa(binary);

    // Detect WebP (RIFF header)
    if (uint8[0] === 0x52 && uint8[1] === 0x49 && uint8[2] === 0x46 && uint8[3] === 0x46) {
        return `data:image/webp;base64,${base64}`;
    }
    // Detect PNG (89 50 4E 47 header)
    if (uint8[0] === 0x89 && uint8[1] === 0x50 && uint8[2] === 0x4E && uint8[3] === 0x47) {
        return `data:image/png;base64,${base64}`;
    }
    // Fallback to JPEG
    return `data:image/jpeg;base64,${base64}`;
}
