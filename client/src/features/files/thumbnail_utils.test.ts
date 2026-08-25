import { describe, it, expect, vi, beforeEach } from 'vitest';
import {
    generateMicroThumbnail,
    generateImageThumbnail,
    generatePdfThumbnail,
    generateDocxThumbnail,
    thumbnailToDataUrl
} from './thumbnail_utils.js';

describe('thumbnailToDataUrl', () => {
    it('returns null for null or undefined input', () => {
        expect(thumbnailToDataUrl(null)).toBeNull();
        expect(thumbnailToDataUrl(undefined)).toBeNull();
    });

    it('returns null for empty array', () => {
        expect(thumbnailToDataUrl(new Uint8Array([]))).toBeNull();
        expect(thumbnailToDataUrl([])).toBeNull();
    });

    it('formats WebP data URL when RIFF header is detected', () => {
        // "RIFF....WEBP"
        const webpBytes = new Uint8Array([0x52, 0x49, 0x46, 0x46, 0x00, 0x00, 0x00, 0x00]);
        const dataUrl = thumbnailToDataUrl(webpBytes);
        expect(dataUrl).toBeTruthy();
        expect(dataUrl).toMatch(/^data:image\/webp;base64,/);
    });

    it('formats PNG data URL when PNG signature is detected', () => {
        // 0x89, 'P', 'N', 'G'
        const pngBytes = new Uint8Array([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]);
        const dataUrl = thumbnailToDataUrl(pngBytes);
        expect(dataUrl).toBeTruthy();
        expect(dataUrl).toMatch(/^data:image\/png;base64,/);
    });

    it('formats JPEG data URL by default for standard image bytes', () => {
        const jpegBytes = new Uint8Array([0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10]);
        const dataUrl = thumbnailToDataUrl(jpegBytes);
        expect(dataUrl).toBeTruthy();
        expect(dataUrl).toMatch(/^data:image\/jpeg;base64,/);
    });

    it('accepts regular number arrays as input', () => {
        const numberArray = [0x52, 0x49, 0x46, 0x46, 0x00, 0x00, 0x00, 0x00];
        const dataUrl = thumbnailToDataUrl(numberArray);
        expect(dataUrl).toMatch(/^data:image\/webp;base64,/);
    });
});

describe('generateMicroThumbnail routing and case insensitivity', () => {
    it('returns null for unsupported file types and extensions', async () => {
        const textFile = new File(['hello world'], 'notes.txt', { type: 'text/plain' });
        const result = await generateMicroThumbnail(textFile);
        expect(result).toBeNull();

        const binFile = new File([new Uint8Array([1, 2, 3])], 'data.bin', { type: 'application/octet-stream' });
        expect(await generateMicroThumbnail(binFile)).toBeNull();

        const csvFile = new File(['a,b,c'], 'data.csv', { type: 'text/csv' });
        expect(await generateMicroThumbnail(csvFile)).toBeNull();
    });

    it('identifies PDF by MIME type or uppercase extension', async () => {
        const pdfFileMime = new File(['not a real pdf'], 'document.bin', { type: 'application/pdf' });
        expect(await generateMicroThumbnail(pdfFileMime)).toBeNull();

        const pdfFileExt = new File(['not a real pdf'], 'DOCUMENT.PDF', { type: 'application/octet-stream' });
        expect(await generateMicroThumbnail(pdfFileExt)).toBeNull();
    });

    it('identifies DOCX by MIME type or uppercase extension', async () => {
        const docxFileMime = new File(['not a real docx'], 'invoice.bin', {
            type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
        });
        expect(await generateMicroThumbnail(docxFileMime)).toBeNull();

        const docxFileExt = new File(['not a real docx'], 'INVOICE.DOCX', { type: 'application/octet-stream' });
        expect(await generateMicroThumbnail(docxFileExt)).toBeNull();
    });

    it('identifies image formats by extension when MIME type is missing', async () => {
        const jpgBytes = new Uint8Array([0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10]);
        const imgFile = new File([jpgBytes], 'RECEIPT.JPG', { type: '' });
        const result = await generateMicroThumbnail(imgFile);
        expect(result).toBeInstanceOf(Uint8Array);
    });
});

describe('generatePdfThumbnail', () => {
    it('handles corrupted PDF bytes without throwing', async () => {
        const corruptedBlob = new Blob([new Uint8Array([0x25, 0x50, 0x44, 0x46, 0x00, 0x99, 0x88])], { type: 'application/pdf' });
        const result = await generatePdfThumbnail(corruptedBlob);
        expect(result).toBeNull();
    });

    it('handles empty blob gracefully', async () => {
        const emptyBlob = new Blob([], { type: 'application/pdf' });
        const result = await generatePdfThumbnail(emptyBlob);
        expect(result).toBeNull();
    });

    it('renders page 1 of a single-page PDF and returns thumbnail bytes', async () => {
        const pdfString = `%PDF-1.4
1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj
2 0 obj<</Type/Pages/Count 1/Kids[3 0 R]>>endobj
3 0 obj<</Type/Page/MediaBox[0 0 200 200]/Parent 2 0 R/Resources<<>>>>endobj
xref
0 4
0000000000 65535 f 
0000000009 00000 n 
0000000052 00000 n 
0000000101 00000 n 
trailer<</Size 4/Root 1 0 R>>
startxref
178
%%EOF`;
        const pdfBlob = new Blob([new TextEncoder().encode(pdfString)], { type: 'application/pdf' });
        const result = await generatePdfThumbnail(pdfBlob, 128);
        expect(result).toBeInstanceOf(Uint8Array);
        expect(result!.length).toBeGreaterThan(0);
        const isWebp = result![0] === 0x52 && result![1] === 0x49;
        const isJpeg = result![0] === 0xFF && result![1] === 0xD8;
        expect(isWebp || isJpeg).toBe(true);
    });

    it('renders first page of a multi-page PDF', async () => {
        const multiPagePdf = `%PDF-1.4
1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj
2 0 obj<</Type/Pages/Count 2/Kids[3 0 R 4 0 R]>>endobj
3 0 obj<</Type/Page/MediaBox[0 0 300 400]/Parent 2 0 R/Resources<<>>>>endobj
4 0 obj<</Type/Page/MediaBox[0 0 300 400]/Parent 2 0 R/Resources<<>>>>endobj
xref
0 5
0000000000 65535 f 
0000000009 00000 n 
0000000052 00000 n 
0000000108 00000 n 
0000000185 00000 n 
trailer<</Size 5/Root 1 0 R>>
startxref
262
%%EOF`;
        const pdfBlob = new Blob([new TextEncoder().encode(multiPagePdf)], { type: 'application/pdf' });
        const result = await generatePdfThumbnail(pdfBlob, 64);
        expect(result).toBeInstanceOf(Uint8Array);
        expect(result!.length).toBeGreaterThan(0);
    });
});

describe('generateDocxThumbnail', () => {
    it('handles non-zip docx files gracefully', async () => {
        const fakeDocx = new Blob([new TextEncoder().encode('corrupted content')], {
            type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
        });
        const result = await generateDocxThumbnail(fakeDocx);
        expect(result).toBeNull();
    });

    it('handles truncated zip header gracefully', async () => {
        // Only 10 bytes of zip header
        const truncated = new Uint8Array([0x50, 0x4B, 0x03, 0x04, 0x14, 0x00, 0x00, 0x00, 0x00, 0x00]);
        const result = await generateDocxThumbnail(new Blob([truncated]));
        expect(result).toBeNull();
    });

    it('handles docx zip archive without embedded thumbnail', async () => {
        const zipBytes = createMockZipFile([
            { name: 'word/document.xml', content: '<w:document></w:document>', method: 0 }
        ]);
        const docxBlob = new Blob([zipBytes as BlobPart], {
            type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
        });
        const result = await generateDocxThumbnail(docxBlob);
        expect(result).toBeNull();
    });

    it('extracts uncompressed embedded thumbnail from docx', async () => {
        const mockJpegBytes = new Uint8Array([0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46]);
        const zipBytes = createMockZipFile([
            { name: 'docProps/thumbnail.jpeg', content: mockJpegBytes, method: 0 }
        ]);
        const docxBlob = new Blob([zipBytes as BlobPart], {
            type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
        });

        const result = await generateDocxThumbnail(docxBlob, 128);
        expect(result).toBeInstanceOf(Uint8Array);
        expect(result!.length).toBeGreaterThan(0);
    });

    it('extracts first embedded image from docx when thumbnail.jpeg is missing', async () => {
        const mockPngBytes = new Uint8Array([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]);
        const zipBytes = createMockZipFile([
            { name: 'word/media/image1.png', content: mockPngBytes, method: 0 }
        ]);
        const docxBlob = new Blob([zipBytes as BlobPart], {
            type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
        });

        const result = await generateDocxThumbnail(docxBlob, 128);
        expect(result).toBeInstanceOf(Uint8Array);
        expect(result!.length).toBeGreaterThan(0);
    });
});

describe('generateImageThumbnail', () => {
    it('generates thumbnail for standard image blob', async () => {
        const imgBytes = new Uint8Array([0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46]);
        const imgBlob = new Blob([imgBytes], { type: 'image/jpeg' });
        const result = await generateImageThumbnail(imgBlob, 128);
        expect(result).toBeInstanceOf(Uint8Array);
        expect(result!.length).toBeGreaterThan(0);
    });
});

/**
 * Helper to construct a minimal ZIP buffer for testing OpenXML extraction
 */
function createMockZipFile(entries: Array<{ name: string; content: string | Uint8Array; method: number }>): Uint8Array {
    const buffers: Uint8Array[] = [];
    const encoder = new TextEncoder();

    for (const entry of entries) {
        const rawContent = typeof entry.content === 'string' ? encoder.encode(entry.content) : entry.content;
        const nameBytes = encoder.encode(entry.name);

        const header = new Uint8Array(30);
        const view = new DataView(header.buffer);
        view.setUint32(0, 0x04034b50, true); // Local file header signature
        view.setUint16(4, 20, true); // Version needed
        view.setUint16(6, 0, true); // General purpose bit flag
        view.setUint16(8, entry.method, true); // Compression method (0 = stored)
        view.setUint16(10, 0, true); // Time
        view.setUint16(12, 0, true); // Date
        view.setUint32(14, 0, true); // CRC-32
        view.setUint32(18, rawContent.length, true); // Compressed size
        view.setUint32(22, rawContent.length, true); // Uncompressed size
        view.setUint16(26, nameBytes.length, true); // Filename length
        view.setUint16(28, 0, true); // Extra field length

        buffers.push(header);
        buffers.push(nameBytes);
        buffers.push(rawContent);
    }

    const totalLength = buffers.reduce((acc, b) => acc + b.length, 0);
    const result = new Uint8Array(totalLength);
    let offset = 0;
    for (const b of buffers) {
        result.set(b, offset);
        offset += b.length;
    }
    return result;
}
