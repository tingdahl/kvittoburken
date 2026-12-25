import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import * as pdfjsLib from 'pdfjs-dist';
import {
    MAX_IMAGE_UPLOAD_BYTES,
    MAX_PDF_UPLOAD_BYTES,
    IMAGE_SKIP_OPTIMIZE_BYTES,
    PDF_OPTIMIZE_THRESHOLD_BYTES,
    computeTargetImageDimensions,
    validateFileSizeForUpload,
    optimizeImageFile,
    isDigitallySignedPdf,
    buildJpegPdf,
    optimizePdfFile,
} from './file_optimizer.js';

// Real minimal 1x1 white baseline JPEG (valid for DCTDecode & pdfjs-dist)
const MINIMAL_1X1_JPEG = new Uint8Array([
    0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00, 0x01,
    0x01, 0x01, 0x00, 0x48, 0x00, 0x48, 0x00, 0x00, 0xFF, 0xDB, 0x00, 0x43,
    0x00, 0x03, 0x02, 0x02, 0x03, 0x02, 0x02, 0x03, 0x03, 0x03, 0x03, 0x04,
    0x03, 0x03, 0x04, 0x05, 0x08, 0x05, 0x05, 0x04, 0x04, 0x05, 0x0A, 0x07,
    0x07, 0x06, 0x08, 0x0C, 0x0A, 0x0C, 0x0C, 0x0B, 0x0A, 0x0B, 0x0B, 0x0D,
    0x0E, 0x12, 0x10, 0x0D, 0x0E, 0x11, 0x0E, 0x0B, 0x0B, 0x10, 0x16, 0x10,
    0x11, 0x13, 0x14, 0x15, 0x15, 0x15, 0x0C, 0x0F, 0x17, 0x18, 0x16, 0x14,
    0x18, 0x12, 0x14, 0x15, 0x14, 0xFF, 0xC0, 0x00, 0x0B, 0x08, 0x00, 0x01,
    0x00, 0x01, 0x01, 0x01, 0x11, 0x00, 0xFF, 0xC4, 0x00, 0x1F, 0x00, 0x00,
    0x01, 0x05, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x00, 0x00, 0x00, 0x00,
    0x00, 0x00, 0x00, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
    0x09, 0x0A, 0x0B, 0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F,
    0x00, 0xD2, 0xCF, 0x20, 0xFF, 0xD9,
]);

function makeFakeBitmap(width: number, height: number) {
    return {
        width,
        height,
        close: vi.fn(),
    } as unknown as ImageBitmap;
}

function makeScannedPdfBytes(targetMinSizeBytes: number): Uint8Array {
    // Minimal PDF containing an image XObject painted on page 1, padded with comments to exceed threshold.
    const encoder = new TextEncoder();
    const parts: Uint8Array[] = [];
    const offsets: number[] = [0];
    let pos = 0;

    const push = (s: string | Uint8Array) => {
        const bytes = typeof s === 'string' ? encoder.encode(s) : s;
        parts.push(bytes);
        pos += bytes.byteLength;
    };
    const obj = (id: number, body: string | Uint8Array[]) => {
        offsets[id] = pos;
        push(`${id} 0 obj\n`);
        if (typeof body === 'string') {
            push(body);
        } else {
            for (const b of body) push(b);
        }
        push('\nendobj\n');
    };

    push('%PDF-1.4\n');
    obj(1, '<< /Type /Catalog /Pages 2 0 R >>');
    obj(2, '<< /Type /Pages /Count 1 /Kids [3 0 R] >>');
    obj(3, '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /XObject << /Im0 5 0 R >> >> /Contents 4 0 R >>');
    const stream = 'q\n595 0 0 842 0 0 cm\n/Im0 Do\nQ\n';
    obj(4, `<< /Length ${stream.length} >>\nstream\n${stream}endstream`);
    obj(5, [
        encoder.encode(`<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ${MINIMAL_1X1_JPEG.byteLength} >>\nstream\n`),
        MINIMAL_1X1_JPEG,
        encoder.encode('\nendstream'),
    ]);

    // Pad with valid PDF comments to make the file exceed targetMinSizeBytes
    if (pos < targetMinSizeBytes) {
        const padNeeded = targetMinSizeBytes - pos;
        const padLine = '%' + 'x'.repeat(79) + '\n';
        const repeats = Math.ceil(padNeeded / padLine.length);
        push(padLine.repeat(repeats));
    }

    const total = 6;
    const xrefPos = pos;
    push(`xref\n0 ${total}\n0000000000 65535 f \n`);
    for (let i = 1; i < total; i++) {
        push(`${String(offsets[i]).padStart(10, '0')} 00000 n \n`);
    }
    push(`trailer\n<< /Size ${total} /Root 1 0 R >>\nstartxref\n${xrefPos}\n%%EOF\n`);

    const out = new Uint8Array(pos);
    let cursor = 0;
    for (const p of parts) {
        out.set(p, cursor);
        cursor += p.byteLength;
    }
    return out;
}

describe('computeTargetImageDimensions', () => {
    it('does not upscale small images', () => {
        expect(computeTargetImageDimensions(800, 600)).toEqual({ width: 800, height: 600 });
    });

    it('downscales 12MP and 48MP photos to receipt-safe dimensions', () => {
        expect(computeTargetImageDimensions(3024, 4032)).toEqual({ width: 1600, height: 2133 });
        expect(computeTargetImageDimensions(6048, 8064)).toEqual({ width: 1600, height: 2133 });
        expect(computeTargetImageDimensions(8064, 6048)).toEqual({ width: 2133, height: 1600 });
    });

    it('preserves readability on tall thermal receipts (1:5 aspect ratio)', () => {
        const target = computeTargetImageDimensions(1200, 6000);
        expect(target).toEqual({ width: 948, height: 4743 });
        expect(target.width).toBeGreaterThan(900);
    });

    it('caps extreme 1:10 strips by long edge', () => {
        expect(computeTargetImageDimensions(600, 6000)).toEqual({ width: 480, height: 4800 });
    });
});

describe('validateFileSizeForUpload', () => {
    it('enforces 3 MiB limit for images', () => {
        const okImg = new File([new Uint8Array(MAX_IMAGE_UPLOAD_BYTES)], 'ok.jpg', { type: 'image/jpeg' });
        expect(validateFileSizeForUpload(okImg)).toEqual({ valid: true, maxBytes: MAX_IMAGE_UPLOAD_BYTES });

        const bigImg = new File([new Uint8Array(MAX_IMAGE_UPLOAD_BYTES + 1)], 'big.png', { type: 'image/png' });
        expect(validateFileSizeForUpload(bigImg)).toEqual({
            valid: false,
            errorKey: 'ERROR_IMAGE_TOO_LARGE',
            maxBytes: MAX_IMAGE_UPLOAD_BYTES,
        });
    });

    it('enforces 15 MiB limit for PDFs', () => {
        const okPdf = new File([new Uint8Array(MAX_PDF_UPLOAD_BYTES)], 'ok.pdf', { type: 'application/pdf' });
        expect(validateFileSizeForUpload(okPdf)).toEqual({ valid: true, maxBytes: MAX_PDF_UPLOAD_BYTES });

        const bigPdf = new File([new Uint8Array(MAX_PDF_UPLOAD_BYTES + 1)], 'big.pdf', { type: 'application/pdf' });
        expect(validateFileSizeForUpload(bigPdf)).toEqual({
            valid: false,
            errorKey: 'ERROR_PDF_TOO_LARGE',
            maxBytes: MAX_PDF_UPLOAD_BYTES,
        });
    });

    it('rejects empty files', () => {
        const empty = new File([], 'empty.jpg', { type: 'image/jpeg' });
        expect(validateFileSizeForUpload(empty).valid).toBe(false);
        expect(validateFileSizeForUpload(empty).errorKey).toBe('ERROR_INVALID_FILE_SIZE');
    });
});

describe('optimizeImageFile', () => {
    const origCreateImageBitmap = globalThis.createImageBitmap;
    const origToBlob = HTMLCanvasElement.prototype.toBlob;

    beforeEach(() => {
        vi.restoreAllMocks();
    });

    afterEach(() => {
        (globalThis as any).createImageBitmap = origCreateImageBitmap;
        HTMLCanvasElement.prototype.toBlob = origToBlob;
    });

    it('skips small JPEG and PNG already within bounds', async () => {
        const bmp = makeFakeBitmap(1000, 1200);
        (globalThis as any).createImageBitmap = vi.fn().mockResolvedValue(bmp);
        const toBlobSpy = vi.fn();
        HTMLCanvasElement.prototype.toBlob = toBlobSpy;

        const smallJpg = new File([new Uint8Array(200 * 1024)], 'small.jpg', { type: 'image/jpeg' });
        const smallPng = new File([new Uint8Array(IMAGE_SKIP_OPTIMIZE_BYTES)], 'small.png', { type: 'image/png' });

        expect(await optimizeImageFile(smallJpg)).toBe(smallJpg);
        expect(await optimizeImageFile(smallPng)).toBe(smallPng);
        expect(toBlobSpy).not.toHaveBeenCalled();
    });

    it('downscales oversized JPEG using quality ladder', async () => {
        const bmp = makeFakeBitmap(4000, 3000);
        (globalThis as any).createImageBitmap = vi.fn().mockResolvedValue(bmp);
        const fillRectSpy = vi.fn();
        const drawImageSpy = vi.fn();
        const mockCtx = { fillStyle: '', fillRect: fillRectSpy, drawImage: drawImageSpy };
        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(mockCtx as any);
        const qualities: Array<number | undefined> = [];

        HTMLCanvasElement.prototype.toBlob = function (cb, type = 'image/jpeg', q) {
            qualities.push(q);
            // First attempt at 0.85 stays > 3 MiB; second attempt at 0.78 drops below 3 MiB
            const size = q !== undefined && q >= 0.85 ? MAX_IMAGE_UPLOAD_BYTES + 100_000 : 400_000;
            Promise.resolve().then(() => cb(new Blob([new Uint8Array(size)], { type })));
        };

        const raw = new File([new Uint8Array(MAX_IMAGE_UPLOAD_BYTES + 500_000)], 'receipt.jpg', { type: 'image/jpeg' });
        const optimized = await optimizeImageFile(raw);

        expect(optimized).not.toBe(raw);
        expect(optimized.name).toBe('receipt.jpg');
        expect(optimized.type).toBe('image/jpeg');
        expect(optimized.size).toBe(400_000);
        expect(qualities).toEqual([0.85, 0.78]);
        expect(fillRectSpy).toHaveBeenCalled();
        expect(drawImageSpy).toHaveBeenCalled();
    });

    it('keeps resized compact PNG as PNG', async () => {
        const bmp = makeFakeBitmap(2400, 3200);
        (globalThis as any).createImageBitmap = vi.fn().mockResolvedValue(bmp);
        const mockCtx = { fillStyle: '', fillRect: vi.fn(), drawImage: vi.fn() };
        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(mockCtx as any);
        HTMLCanvasElement.prototype.toBlob = function (cb, type = 'image/png') {
            const size = type === 'image/png' ? 300_000 : 150_000;
            Promise.resolve().then(() => cb(new Blob([new Uint8Array(size)], { type })));
        };

        const raw = new File([new Uint8Array(2 * 1024 * 1024)], 'screenshot.png', { type: 'image/png' });
        const optimized = await optimizeImageFile(raw);

        expect(optimized.name).toBe('screenshot.png');
        expect(optimized.type).toBe('image/png');
        expect(optimized.size).toBe(300_000);
    });

    it('converts large PNG to JPG on white background when PNG stays > 1 MiB', async () => {
        const bmp = makeFakeBitmap(2400, 3200);
        (globalThis as any).createImageBitmap = vi.fn().mockResolvedValue(bmp);

        let fillStyleUsed = '';
        const mockCtx: any = {
            fillStyle: '',
            fillRect: vi.fn(() => {
                fillStyleUsed = String(mockCtx.fillStyle).toUpperCase();
            }),
            drawImage: vi.fn(),
        };
        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(mockCtx);

        HTMLCanvasElement.prototype.toBlob = function (cb, type = 'image/png') {
            const size = type === 'image/png' ? 1.5 * 1024 * 1024 : 350_000;
            Promise.resolve().then(() => cb(new Blob([new Uint8Array(size)], { type })));
        };

        const raw = new File([new Uint8Array(4 * 1024 * 1024)], 'scan.PNG', { type: 'image/png' });
        const optimized = await optimizeImageFile(raw);

        expect(optimized.name).toBe('scan.jpg');
        expect(optimized.type).toBe('image/jpeg');
        expect(optimized.size).toBe(350_000);
        expect(mockCtx.fillRect).toHaveBeenCalled();
        expect(fillStyleUsed).toBe('#FFFFFF');
    });

    it('never replaces an under-limit original with a larger output', async () => {
        const bmp = makeFakeBitmap(2000, 2000);
        (globalThis as any).createImageBitmap = vi.fn().mockResolvedValue(bmp);
        HTMLCanvasElement.prototype.toBlob = function (cb, type = 'image/jpeg') {
            Promise.resolve().then(() => cb(new Blob([new Uint8Array(900_000)], { type })));
        };

        const raw = new File([new Uint8Array(600_000)], 'compact.jpg', { type: 'image/jpeg' });
        expect(await optimizeImageFile(raw)).toBe(raw);
    });

    it('falls back to original file when image decoding fails', async () => {
        (globalThis as any).createImageBitmap = vi.fn().mockRejectedValue(new Error('decode failed'));
        const origImage = globalThis.Image;
        (globalThis as any).Image = undefined;

        try {
            const raw = new File([new Uint8Array(800_000)], 'broken.jpg', { type: 'image/jpeg' });
            expect(await optimizeImageFile(raw)).toBe(raw);
        } finally {
            (globalThis as any).Image = origImage;
        }
    });
});

describe('isDigitallySignedPdf', () => {
    it('detects PDFs containing /ByteRange with /Sig or /SubFilter', () => {
        const enc = new TextEncoder();
        expect(isDigitallySignedPdf(enc.encode('<< /Type /Sig /ByteRange [0 10 20 30] >>'))).toBe(true);
        expect(isDigitallySignedPdf(enc.encode('<< /SubFilter /adbe.pkcs7.detached /ByteRange [0 1 2 3] >>'))).toBe(true);
        expect(isDigitallySignedPdf(enc.encode('<< /Type /Catalog /Pages 2 0 R >>'))).toBe(false);
        expect(isDigitallySignedPdf(enc.encode('<< /ByteRange [0 1 2 3] >>'))).toBe(false);
    });
});

describe('buildJpegPdf', () => {
    it('builds a valid multi-page PDF parseable by pdfjs-dist preserving MediaBox dimensions', async () => {
        const pdfBytes = buildJpegPdf([
            { jpegBytes: MINIMAL_1X1_JPEG, pixelWidth: 1, pixelHeight: 1, pointWidth: 595, pointHeight: 842 },
            { jpegBytes: MINIMAL_1X1_JPEG, pixelWidth: 1, pixelHeight: 1, pointWidth: 420, pointHeight: 595 },
        ]);

        const task = pdfjsLib.getDocument({
            data: pdfBytes.slice(),
            disableFontFace: true,
            useSystemFonts: false,
        });
        const doc = await task.promise;

        try {
            expect(doc.numPages).toBe(2);
            const p1 = await doc.getPage(1);
            const v1 = p1.getViewport({ scale: 1 });
            expect(Math.round(v1.width)).toBe(595);
            expect(Math.round(v1.height)).toBe(842);

            const p2 = await doc.getPage(2);
            const v2 = p2.getViewport({ scale: 1 });
            expect(Math.round(v2.width)).toBe(420);
            expect(Math.round(v2.height)).toBe(595);
        } finally {
            await doc.cleanup();
            await task.destroy();
        }
    });
});

describe('optimizePdfFile', () => {
    const origToBlob = HTMLCanvasElement.prototype.toBlob;

    afterEach(() => {
        HTMLCanvasElement.prototype.toBlob = origToBlob;
    });

    it('skips PDFs at or below 1.5 MiB threshold', async () => {
        const smallPdf = new File([new Uint8Array(PDF_OPTIMIZE_THRESHOLD_BYTES)], 'small.pdf', {
            type: 'application/pdf',
        });
        expect(await optimizePdfFile(smallPdf)).toBe(smallPdf);
    });

    it('skips digitally signed PDFs even when oversized', async () => {
        const payload = new Uint8Array(PDF_OPTIMIZE_THRESHOLD_BYTES + 10_000);
        const sig = new TextEncoder().encode('%PDF-1.4 /ByteRange [0 1 2 3] /Sig ');
        payload.set(sig, 0);
        const signedPdf = new File([payload], 'signed.pdf', { type: 'application/pdf' });
        expect(await optimizePdfFile(signedPdf)).toBe(signedPdf);
    });

    it('compresses a large scanned PDF into a smaller valid PDF parseable by pdfjs-dist', async () => {
        HTMLCanvasElement.prototype.toBlob = function (cb) {
            Promise.resolve().then(() => cb(new Blob([MINIMAL_1X1_JPEG], { type: 'image/jpeg' })));
        };

        const rawBytes = makeScannedPdfBytes(PDF_OPTIMIZE_THRESHOLD_BYTES + 100_000);
        const scannedFile = new File([rawBytes], 'scan.pdf', { type: 'application/pdf' });

        const optimized = await optimizePdfFile(scannedFile);
        expect(optimized).not.toBe(scannedFile);
        expect(optimized.type).toBe('application/pdf');
        expect(optimized.name).toBe('scan.pdf');
        expect(optimized.size).toBeLessThan(scannedFile.size * 0.85);

        const task = pdfjsLib.getDocument({
            data: new Uint8Array(await optimized.arrayBuffer()),
            disableFontFace: true,
            useSystemFonts: false,
        });
        const parsed = await task.promise;
        try {
            expect(parsed.numPages).toBe(1);
        } finally {
            await parsed.cleanup();
            await task.destroy();
        }
    });

    it('skips native vector text PDFs with no raster images', async () => {
        // Construct a PDF with real text and NO images, padded past 1.5 MiB
        const encoder = new TextEncoder();
        const stream = 'BT /F1 12 Tf 72 720 Td (Invoice 12345 Total 1000 SEK VAT 250 SEK Payment due in 30 days) Tj ET\n';
        const parts: string[] = [
            '%PDF-1.4\n',
            '1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n',
            '2 0 obj\n<< /Type /Pages /Count 1 /Kids [3 0 R] >>\nendobj\n',
            '3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>\nendobj\n',
            `4 0 obj\n<< /Length ${stream.length} >>\nstream\n${stream}endstream\nendobj\n`,
            '5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n',
        ];
        const pad = ('%' + 'a'.repeat(79) + '\n').repeat(Math.ceil((PDF_OPTIMIZE_THRESHOLD_BYTES + 100_000) / 81));
        const pdfText = parts.join('') + pad + 'trailer\n<< /Root 1 0 R >>\n%%EOF\n';
        const vectorFile = new File([encoder.encode(pdfText)], 'vector.pdf', { type: 'application/pdf' });

        expect(await optimizePdfFile(vectorFile)).toBe(vectorFile);
    });
});
