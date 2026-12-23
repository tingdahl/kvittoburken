import { describe, it, expect } from 'vitest';
import { validatePdfSafety } from './pdf_validator.js';

const enc = new TextEncoder();

async function deflateZlib(input: Uint8Array): Promise<Uint8Array> {
    const cs = new CompressionStream('deflate');
    const writer = cs.writable.getWriter();
    const copy = new Uint8Array(input.byteLength);
    copy.set(input);
    const writePromise = writer.write(copy).then(() => writer.close());
    const reader = cs.readable.getReader();
    const chunks: Uint8Array[] = [];
    let total = 0;
    while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        chunks.push(value);
        total += value.byteLength;
    }
    await writePromise;
    const out = new Uint8Array(total);
    let offset = 0;
    for (const chunk of chunks) {
        out.set(chunk, offset);
        offset += chunk.byteLength;
    }
    return out;
}

function concatBytes(...parts: Uint8Array[]): Uint8Array {
    const total = parts.reduce((sum, p) => sum + p.byteLength, 0);
    const out = new Uint8Array(total);
    let offset = 0;
    for (const p of parts) {
        out.set(p, offset);
        offset += p.byteLength;
    }
    return out;
}

function makePdfWithObjects(objects: Array<string | Uint8Array>, trailerExtra = ''): Uint8Array {
    const chunks: Uint8Array[] = [enc.encode('%PDF-1.7\n')];
    for (const obj of objects) {
        chunks.push(typeof obj === 'string' ? enc.encode(obj + '\n') : concatBytes(obj, enc.encode('\n')));
    }
    chunks.push(enc.encode(`trailer\n<< /Size ${objects.length + 1} /Root 1 0 R ${trailerExtra} >>\n%%EOF\n`));
    return concatBytes(...chunks);
}

describe('validatePdfSafety', () => {
    it('accepts a clean minimal PDF', async () => {
        const pdf = makePdfWithObjects([
            '1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj',
            '2 0 obj << /Type /Pages /Kids [] /Count 0 >> endobj',
        ]);
        expect(await validatePdfSafety(pdf)).toEqual({ safe: true });
    });

    it('accepts XMP /Metadata and normal /URI hyperlinks', async () => {
        const xmp = '<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF/></x:xmpmeta>';
        const pdf = makePdfWithObjects([
            '1 0 obj << /Type /Catalog /Metadata 2 0 R /Pages 3 0 R >> endobj',
            `2 0 obj << /Type /Metadata /Subtype /XML /Length ${xmp.length} >>\nstream\n${xmp}\nendstream\nendobj`,
            '3 0 obj << /Type /Pages /Kids [4 0 R] /Count 1 >> endobj',
            '4 0 obj << /Type /Page /Annots [5 0 R] >> endobj',
            '5 0 obj << /Type /Annot /Subtype /Link /A << /S /URI /URI (https://kvittoburken.se) >> >> endobj',
        ]);
        expect(await validatePdfSafety(pdf)).toEqual({ safe: true });
    });

    it('does not false-positive on binary image stream content containing /JS bytes', async () => {
        const binaryStream = enc.encode('BINARY /JS /Encrypt /Launch DATA');
        const pdf = makePdfWithObjects([
            '1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj',
            concatBytes(
                enc.encode(`2 0 obj << /Type /XObject /Subtype /Image /Length ${binaryStream.byteLength} >>\nstream\n`),
                binaryStream,
                enc.encode('\nendstream\nendobj')
            ),
        ]);
        expect(await validatePdfSafety(pdf)).toEqual({ safe: true });
    });

    it('accepts Factur-X / ZUGFeRD embedded XML invoice metadata (uncompressed and FlateDecode)', async () => {
        const xml = '<?xml version="1.0" encoding="UTF-8"?><rsm:CrossIndustryInvoice xmlns:rsm="urn:un:unece:uncefact:data:standard:CrossIndustryInvoice:100"></rsm:CrossIndustryInvoice>';
        const pdfPlain = makePdfWithObjects([
            '1 0 obj << /Type /Catalog /Names << /EmbeddedFiles << /Names [(factur-x.xml) 2 0 R] >> >> >> endobj',
            '2 0 obj << /Type /Filespec /F (factur-x.xml) /UF (factur-x.xml) /EF << /F 3 0 R /UF 3 0 R >> >> endobj',
            `3 0 obj << /Type /EmbeddedFile /Subtype /text#2Fxml /Length ${xml.length} >>\nstream\n${xml}\nendstream\nendobj`,
        ]);
        expect(await validatePdfSafety(pdfPlain)).toEqual({ safe: true });

        const compressedXml = await deflateZlib(enc.encode(xml));
        const pdfCompressed = makePdfWithObjects([
            '1 0 obj << /Type /Catalog /Names << /EmbeddedFiles << /Names [(zugferd-invoice.xml) 2 0 R] >> >> >> endobj',
            '2 0 obj << /Type /Filespec /F (zugferd-invoice.xml) /EF << /F 3 0 R >> >> endobj',
            concatBytes(
                enc.encode(`3 0 obj << /Type /EmbeddedFile /Subtype /application#2Fxml /Filter /FlateDecode /Length ${compressedXml.byteLength} >>\nstream\n`),
                compressedXml,
                enc.encode('\nendstream\nendobj')
            ),
        ]);
        expect(await validatePdfSafety(pdfCompressed)).toEqual({ safe: true });
    });

    it('rejects encrypted PDFs', async () => {
        const pdf = makePdfWithObjects(
            ['1 0 obj << /Type /Catalog >> endobj'],
            '/Encrypt 9 0 R'
        );
        const res = await validatePdfSafety(pdf);
        expect(res.safe).toBe(false);
    });

    it.each([
        '/JavaScript (app.alert(1))',
        '/JS (app.alert(1))',
        '/J#61vaScript (app.alert(1))',
        '/Launch << /F (cmd.exe) >>',
        '/OpenAction << /S /URI >>',
        '/AA << /O 2 0 R >>',
        '/RichMedia 2 0 R',
        '/XFA 2 0 R',
        '/SubmitForm 2 0 R',
        '/ImportData 2 0 R',
        '/GoToE 2 0 R',
        '/GoToR 2 0 R',
    ])('rejects disallowed active PDF directive: %s', async (directive) => {
        const pdf = makePdfWithObjects([`1 0 obj << /Type /Catalog ${directive} >> endobj`]);
        const res = await validatePdfSafety(pdf);
        expect(res.safe).toBe(false);
    });

    it('rejects /JavaScript hidden inside a /FlateDecode /ObjStm compressed object stream', async () => {
        const hiddenObj = '<< /S /JavaScript /JS (app.alert(1)) >>';
        const header = '5 0 ';
        const payload = await deflateZlib(enc.encode(header + hiddenObj));
        const pdf = makePdfWithObjects([
            '1 0 obj << /Type /Catalog >> endobj',
            concatBytes(
                enc.encode(`2 0 obj << /Type /ObjStm /N 1 /First ${header.length} /Filter /FlateDecode /Length ${payload.byteLength} >>\nstream\n`),
                payload,
                enc.encode('\nendstream\nendobj')
            ),
        ]);
        const res = await validatePdfSafety(pdf);
        expect(res.safe).toBe(false);
    });

    it('rejects non-XML embedded files and malicious XML payloads', async () => {
        const exePdf = makePdfWithObjects([
            '1 0 obj << /Type /Catalog /Names << /EmbeddedFiles << /Names [(payload.exe) 2 0 R] >> >> >> endobj',
            '2 0 obj << /Type /Filespec /F (payload.exe) /EF << /F 3 0 R >> >> endobj',
            '3 0 obj << /Type /EmbeddedFile /Length 20 >>\nstream\nMZFAKEEXECUTABLEDATA\nendstream\nendobj',
        ]);
        expect((await validatePdfSafety(exePdf)).safe).toBe(false);

        const scriptXml = '<?xml version="1.0"?><invoice><script>alert(1)</script></invoice>';
        const scriptXmlPdf = makePdfWithObjects([
            '1 0 obj << /Type /Catalog /Names << /EmbeddedFiles << /Names [(invoice.xml) 2 0 R] >> >> >> endobj',
            '2 0 obj << /Type /Filespec /F (invoice.xml) /EF << /F 3 0 R >> >> endobj',
            `3 0 obj << /Type /EmbeddedFile /Subtype /text#2Fxml /Length ${scriptXml.length} >>\nstream\n${scriptXml}\nendstream\nendobj`,
        ]);
        expect((await validatePdfSafety(scriptXmlPdf)).safe).toBe(false);

        const spoofedXml = 'MZnotactuallyxml';
        const spoofedXmlPdf = makePdfWithObjects([
            '1 0 obj << /Type /Catalog /Names << /EmbeddedFiles << /Names [(invoice.xml) 2 0 R] >> >> >> endobj',
            '2 0 obj << /Type /Filespec /F (invoice.xml) /EF << /F 3 0 R >> >> endobj',
            `3 0 obj << /Type /EmbeddedFile /Length ${spoofedXml.length} >>\nstream\n${spoofedXml}\nendstream\nendobj`,
        ]);
        expect((await validatePdfSafety(spoofedXmlPdf)).safe).toBe(false);
    });
});
