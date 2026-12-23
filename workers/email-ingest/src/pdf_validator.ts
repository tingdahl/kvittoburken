import { PdfValidationResult } from './types.js';

const MAX_OBJSTM_TOTAL_DECOMPRESSED_BYTES = 10 * 1024 * 1024; // 10 MiB total across /ObjStm
const MAX_XML_DECOMPRESSED_BYTES = 5 * 1024 * 1024; // 5 MiB per embedded XML
const MAX_XML_TOTAL_DECOMPRESSED_BYTES = 10 * 1024 * 1024; // 10 MiB total across embedded XML

const FORBIDDEN_PDF_KEYS = [
    'Encrypt',
    'JavaScript',
    'JS',
    'Launch',
    'OpenAction',
    'AA',
    'RichMedia',
    'Flash',
    'Sound',
    'Movie',
    'Rendition',
    'Screen',
    'XFA',
    'SubmitForm',
    'ImportData',
    'ResetForm',
    'GoToR',
    'GoToE',
];

const EMBEDDED_FILE_KEYS = ['EmbeddedFiles', 'Filespec', 'EF'];
const ALLOWED_XML_SUBTYPES = new Set(['text/xml', 'application/xml']);
const FORBIDDEN_XML_PATTERNS = [/<script\b/i, /javascript\s*:/i];

interface PdfIndirectObject {
    id: string;
    dictText: string;
    rawStream?: Uint8Array;
}

const latin1Decoder = new TextDecoder('latin1');
const utf8FatalDecoder = new TextDecoder('utf-8', { fatal: true });

function bytesToLatin1(bytes: Uint8Array): string {
    return latin1Decoder.decode(bytes);
}

/**
 * Decodes PDF name hex escapes (e.g. `/J#61vaScript` -> `/JavaScript`).
 * Only operates on PDF name tokens beginning with `/`.
 */
export function decodePdfNameHexEscapes(text: string): string {
    return text.replace(/\/([^\s/<>\[\]()%{}]+)/g, (_match, rawName: string) => {
        const decoded = rawName.replace(/#([0-9a-fA-F]{2})/g, (_m, hex: string) =>
            String.fromCharCode(parseInt(hex, 16))
        );
        return `/${decoded}`;
    });
}

function hasPdfNameKey(decodedText: string, key: string): boolean {
    const pattern = new RegExp(`/${key}(?=[\\s/<>\\[\\]()%{}]|$)`);
    return pattern.test(decodedText);
}

/**
 * Strips raw `stream ... endstream` payloads from PDF text so binary image/font data
 * is never mistaken for dictionary keys.
 */
function stripStreamPayloads(rawText: string): string {
    let result = '';
    let pos = 0;

    while (pos < rawText.length) {
        const streamIdx = rawText.indexOf('stream', pos);
        if (streamIdx === -1) {
            result += rawText.slice(pos);
            break;
        }

        // Ensure `stream` is a standalone keyword, not part of `endstream` or a name/word.
        const prevChar = streamIdx > 0 ? rawText[streamIdx - 1] : '\n';
        const nextChar = rawText[streamIdx + 6] ?? '';
        const isKeywordStart = /[\s>\]\)]/.test(prevChar);
        const isKeywordEnd = nextChar === '\r' || nextChar === '\n';

        if (!isKeywordStart || !isKeywordEnd) {
            result += rawText.slice(pos, streamIdx + 6);
            pos = streamIdx + 6;
            continue;
        }

        result += rawText.slice(pos, streamIdx);
        const endStreamIdx = rawText.indexOf('endstream', streamIdx + 6);
        if (endStreamIdx === -1) {
            // Malformed unclosed stream; keep remainder so caller can fail closed if suspicious
            result += rawText.slice(streamIdx);
            break;
        }
        result += ' ';
        pos = endStreamIdx + 9;
    }

    return result;
}

/**
 * Decompresses a zlib-wrapped FlateDecode stream with a strict byte cap to defend against zip bombs.
 */
async function decompressFlateWithLimit(data: Uint8Array, maxBytes: number): Promise<Uint8Array> {
    const ds = new DecompressionStream('deflate');
    const writer = ds.writable.getWriter();
    const copy = new Uint8Array(data.byteLength);
    copy.set(data);
    // Do not await write before reading; drain reader concurrently to avoid deadlocking large streams.
    const writePromise = writer.write(copy).then(() => writer.close());
    writePromise.catch(() => {
        // Error will be surfaced on reader.read()
    });

    const reader = ds.readable.getReader();
    const chunks: Uint8Array[] = [];
    let total = 0;

    try {
        while (true) {
            const { done, value } = await reader.read();
            if (done) {
                break;
            }
            total += value.byteLength;
            if (total > maxBytes) {
                await reader.cancel('decompressed size limit exceeded');
                throw new Error('Decompressed stream exceeds safety limit');
            }
            chunks.push(value);
        }
        await writePromise;
    } catch (err) {
        await reader.cancel().catch(() => {});
        throw err;
    }

    const out = new Uint8Array(total);
    let offset = 0;
    for (const chunk of chunks) {
        out.set(chunk, offset);
        offset += chunk.byteLength;
    }
    return out;
}

function getStreamBody(pdfBytes: Uint8Array, rawText: string, objStart: number, objEnd: number): Uint8Array | undefined {
    const dictEnd = rawText.indexOf('stream', objStart);
    if (dictEnd === -1 || dictEnd >= objEnd) {
        return undefined;
    }

    // Verify `stream` is not part of `endstream` or another identifier
    const prev = dictEnd > objStart ? rawText[dictEnd - 1] : '\n';
    if (!/[\s>\]\)]/.test(prev)) {
        return undefined;
    }

    let dataStart = dictEnd + 6;
    if (rawText[dataStart] === '\r' && rawText[dataStart + 1] === '\n') {
        dataStart += 2;
    } else if (rawText[dataStart] === '\n' || rawText[dataStart] === '\r') {
        dataStart += 1;
    } else {
        return undefined;
    }

    const endStreamIdx = rawText.indexOf('endstream', dataStart);
    if (endStreamIdx === -1 || endStreamIdx > objEnd) {
        return undefined;
    }

    let dataEnd = endStreamIdx;
    // Trim a single trailing EOL before `endstream` per PDF spec §7.3.8.1
    if (dataEnd >= dataStart + 2 && pdfBytes[dataEnd - 2] === 0x0d && pdfBytes[dataEnd - 1] === 0x0a) {
        dataEnd -= 2;
    } else if (dataEnd >= dataStart + 1 && (pdfBytes[dataEnd - 1] === 0x0a || pdfBytes[dataEnd - 1] === 0x0d)) {
        dataEnd -= 1;
    }

    return pdfBytes.subarray(dataStart, dataEnd);
}

function parseTopLevelObjects(pdfBytes: Uint8Array, rawText: string): Map<string, PdfIndirectObject> {
    const objects = new Map<string, PdfIndirectObject>();
    const objRegex = /(?:^|[\r\n\s])(\d+)\s+(\d+)\s+obj(?=[\s<\[/(])/g;

    let match: RegExpExecArray | null;
    while ((match = objRegex.exec(rawText)) !== null) {
        const objNum = match[1];
        const genNum = match[2];
        const bodyStart = match.index + match[0].length;
        const endObjIdx = rawText.indexOf('endobj', bodyStart);
        if (endObjIdx === -1) {
            continue;
        }

        const rawStream = getStreamBody(pdfBytes, rawText, bodyStart, endObjIdx);
        const streamKeywordPos = rawStream ? rawText.indexOf('stream', bodyStart) : endObjIdx;
        const dictText = rawText.slice(bodyStart, streamKeywordPos);

        objects.set(`${objNum} ${genNum}`, {
            id: `${objNum} ${genNum}`,
            dictText,
            rawStream,
        });

        objRegex.lastIndex = endObjIdx + 6;
    }

    return objects;
}

function parseFilterNames(decodedDict: string): string[] | null {
    // Array form: /Filter [/FlateDecode /ASCII85Decode]
    const arrayMatch = decodedDict.match(/\/Filter\s*\[([^\]]*)\]/);
    if (arrayMatch) {
        const names: string[] = [];
        const nameRegex = /\/([^\s/<>\[\]()%{}]+)/g;
        let m: RegExpExecArray | null;
        while ((m = nameRegex.exec(arrayMatch[1])) !== null) {
            names.push(m[1]);
        }
        return names;
    }

    // Single name form: /Filter /FlateDecode
    const singleMatch = decodedDict.match(/\/Filter\s*\/([^\s/<>\[\]()%{}]+)/);
    if (singleMatch) {
        return [singleMatch[1]];
    }

    // Check if /Filter exists in an unparseable form (e.g. indirect ref)
    if (hasPdfNameKey(decodedDict, 'Filter')) {
        return null;
    }

    return [];
}

async function decodeStreamBytes(obj: PdfIndirectObject, maxBytes: number): Promise<Uint8Array> {
    if (!obj.rawStream) {
        throw new Error('Missing stream bytes');
    }

    const decodedDict = decodePdfNameHexEscapes(obj.dictText);
    const filters = parseFilterNames(decodedDict);
    if (filters === null) {
        throw new Error('Unsupported indirect or malformed /Filter');
    }

    if (filters.length === 0) {
        if (obj.rawStream.byteLength > maxBytes) {
            throw new Error('Stream exceeds safety limit');
        }
        return obj.rawStream;
    }

    if (filters.length === 1 && (filters[0] === 'FlateDecode' || filters[0] === 'Fl')) {
        return await decompressFlateWithLimit(obj.rawStream, maxBytes);
    }

    throw new Error(`Unsupported stream filter: ${filters.join(',')}`);
}

function parsePdfStringValue(text: string, key: string): string | null {
    // Hex string form: /UF <FEFF0066...>
    const hexPattern = new RegExp(`/${key}\\s*<([0-9a-fA-F\\s]*)>`);
    const hexMatch = text.match(hexPattern);
    if (hexMatch) {
        const cleanHex = hexMatch[1].replace(/\s+/g, '');
        if (cleanHex.length % 2 !== 0) {
            return null;
        }
        const bytes = new Uint8Array(cleanHex.length / 2);
        for (let i = 0; i < cleanHex.length; i += 2) {
            bytes[i / 2] = parseInt(cleanHex.slice(i, i + 2), 16);
        }
        // UTF-16BE BOM
        if (bytes.length >= 2 && bytes[0] === 0xfe && bytes[1] === 0xff) {
            return new TextDecoder('utf-16be').decode(bytes.subarray(2));
        }
        return bytesToLatin1(bytes);
    }

    // Literal string form: /F (factur-x.xml)
    const litStartPattern = new RegExp(`/${key}\\s*\\(`);
    const startMatch = litStartPattern.exec(text);
    if (!startMatch) {
        return null;
    }

    let i = startMatch.index + startMatch[0].length;
    let depth = 1;
    let result = '';
    while (i < text.length && depth > 0) {
        const ch = text[i];
        if (ch === '\\' && i + 1 < text.length) {
            const next = text[i + 1];
            if (next === 'n') result += '\n';
            else if (next === 'r') result += '\r';
            else if (next === 't') result += '\t';
            else result += next;
            i += 2;
            continue;
        }
        if (ch === '(') {
            depth++;
            result += ch;
        } else if (ch === ')') {
            depth--;
            if (depth > 0) {
                result += ch;
            }
        } else {
            result += ch;
        }
        i++;
    }

    return depth === 0 ? result : null;
}

function extractEmbeddedFileRefs(dictText: string): string[] {
    const efMatch = dictText.match(/\/EF\s*<<([\s\S]*?)>>/);
    if (!efMatch) {
        return [];
    }
    const efBody = decodePdfNameHexEscapes(efMatch[1]);
    const refs: string[] = [];
    const refRegex = /\/(?:UF|F)\s+(\d+)\s+(\d+)\s+R/g;
    let m: RegExpExecArray | null;
    while ((m = refRegex.exec(efBody)) !== null) {
        const id = `${m[1]} ${m[2]}`;
        if (!refs.includes(id)) {
            refs.push(id);
        }
    }
    return refs;
}

function hasExecutableSignature(bytes: Uint8Array): boolean {
    // Windows PE/MZ
    if (bytes.length >= 2 && bytes[0] === 0x4d && bytes[1] === 0x5a) return true;
    // Linux ELF
    if (bytes.length >= 4 && bytes[0] === 0x7f && bytes[1] === 0x45 && bytes[2] === 0x4c && bytes[3] === 0x46) return true;
    // ZIP/JAR/DOCX
    if (bytes.length >= 4 && bytes[0] === 0x50 && bytes[1] === 0x4b && bytes[2] === 0x03 && bytes[3] === 0x04) return true;
    // Shell script shebang
    if (bytes.length >= 2 && bytes[0] === 0x23 && bytes[1] === 0x21) return true;
    return false;
}

function validateXmlContent(bytes: Uint8Array): PdfValidationResult {
    if (bytes.byteLength === 0) {
        return { safe: false, reason: 'Embedded XML invoice metadata is empty' };
    }
    if (hasExecutableSignature(bytes)) {
        return { safe: false, reason: 'Embedded file contains executable or archive signature' };
    }

    let text: string;
    try {
        text = utf8FatalDecoder.decode(bytes);
    } catch {
        return { safe: false, reason: 'Embedded XML file is not valid UTF-8 text' };
    }

    const trimmed = text.replace(/^\uFEFF/, '').trimStart();
    if (!trimmed.startsWith('<?xml') && !trimmed.startsWith('<')) {
        return { safe: false, reason: 'Embedded file does not contain valid XML content' };
    }

    for (const pattern of FORBIDDEN_XML_PATTERNS) {
        if (pattern.test(trimmed)) {
            return { safe: false, reason: 'Embedded XML contains disallowed script content' };
        }
    }

    return { safe: true };
}

/**
 * Inspects a PDF for encryption, active/executable/script actions, and non-XML embedded files,
 * while permitting standard XMP `/Metadata`, `/URI` links, and embedded XML invoice metadata
 * (such as Factur-X, ZUGFeRD, XRechnung, or Peppol).
 */
export async function validatePdfSafety(pdfBytes: Uint8Array): Promise<PdfValidationResult> {
    if (pdfBytes.byteLength < 8) {
        return { safe: false, reason: 'PDF file is too small or truncated' };
    }

    const rawText = bytesToLatin1(pdfBytes);
    const headerSlice = rawText.slice(0, 1024);
    if (!headerSlice.includes('%PDF-')) {
        return { safe: false, reason: 'File does not contain a valid PDF header' };
    }

    // 1. Parse top-level indirect objects and build syntax-only corpus (excluding binary stream bodies).
    const objects = parseTopLevelObjects(pdfBytes, rawText);
    const syntaxChunks: string[] = [decodePdfNameHexEscapes(stripStreamPayloads(rawText))];

    // 2. Decompress and scan all /ObjStm compressed object streams (PDF 1.5+).
    let totalObjStmBytes = 0;
    for (const obj of objects.values()) {
        const decodedDict = decodePdfNameHexEscapes(obj.dictText);
        if (!/\/Type\s*\/ObjStm\b/.test(decodedDict)) {
            continue;
        }
        if (!obj.rawStream) {
            return { safe: false, reason: 'PDF contains an unreadable compressed object stream' };
        }

        const nMatch = decodedDict.match(/\/N\s+(\d+)/);
        const firstMatch = decodedDict.match(/\/First\s+(\d+)/);
        if (!nMatch || !firstMatch) {
            return { safe: false, reason: 'PDF contains a malformed compressed object stream header' };
        }

        const remainingBudget = MAX_OBJSTM_TOTAL_DECOMPRESSED_BYTES - totalObjStmBytes;
        if (remainingBudget <= 0) {
            return { safe: false, reason: 'PDF compressed object streams exceed safety limit' };
        }

        let decompressed: Uint8Array;
        try {
            decompressed = await decodeStreamBytes(obj, remainingBudget);
        } catch {
            return { safe: false, reason: 'PDF contains an encrypted, unsupported, or oversized object stream' };
        }

        totalObjStmBytes += decompressed.byteLength;
        const objStmText = bytesToLatin1(decompressed);
        const nCount = parseInt(nMatch[1], 10);
        const firstOffset = parseInt(firstMatch[1], 10);

        if (firstOffset > objStmText.length) {
            return { safe: false, reason: 'PDF compressed object stream offset is out of bounds' };
        }

        const headerNums = objStmText.slice(0, firstOffset).trim().split(/\s+/);
        if (headerNums.length < nCount * 2) {
            return { safe: false, reason: 'PDF compressed object stream index is truncated' };
        }

        const entries: Array<{ objNum: string; relOffset: number }> = [];
        for (let i = 0; i < nCount; i++) {
            const objNum = headerNums[i * 2];
            const relOffset = parseInt(headerNums[i * 2 + 1], 10);
            if (!/^\d+$/.test(objNum) || Number.isNaN(relOffset)) {
                return { safe: false, reason: 'PDF compressed object stream index is invalid' };
            }
            entries.push({ objNum, relOffset });
        }

        for (let i = 0; i < entries.length; i++) {
            const start = firstOffset + entries[i].relOffset;
            const end = i + 1 < entries.length ? firstOffset + entries[i + 1].relOffset : objStmText.length;
            if (start > objStmText.length || end > objStmText.length || end < start) {
                return { safe: false, reason: 'PDF compressed object stream entry is out of bounds' };
            }
            const body = objStmText.slice(start, end);
            const id = `${entries[i].objNum} 0`;
            if (!objects.has(id)) {
                objects.set(id, { id, dictText: body });
            }
            syntaxChunks.push(decodePdfNameHexEscapes(body));
        }
    }

    // 3. Check all scanned syntax for encryption and forbidden/active PDF keys.
    const combinedSyntax = syntaxChunks.join('\n');
    for (const key of FORBIDDEN_PDF_KEYS) {
        if (hasPdfNameKey(combinedSyntax, key)) {
            if (key === 'Encrypt') {
                return { safe: false, reason: 'Encrypted PDFs are not allowed' };
            }
            return { safe: false, reason: `PDF contains disallowed active content (/${key})` };
        }
    }

    // 4. Verify embedded files: allow ONLY verified XML invoice metadata attachments.
    const hasEmbeddedMarker = EMBEDDED_FILE_KEYS.some((key) => hasPdfNameKey(combinedSyntax, key));
    if (!hasEmbeddedMarker) {
        return { safe: true };
    }

    const filespecObjects: PdfIndirectObject[] = [];
    for (const obj of objects.values()) {
        const decodedDict = decodePdfNameHexEscapes(obj.dictText);
        if (hasPdfNameKey(decodedDict, 'EF') || /\/Type\s*\/Filespec\b/.test(decodedDict)) {
            filespecObjects.push(obj);
        }
    }

    if (filespecObjects.length === 0) {
        return { safe: false, reason: 'PDF contains unverified embedded file references' };
    }

    let totalXmlBytes = 0;
    let verifiedCount = 0;

    for (const fsObj of filespecObjects) {
        const decodedDict = decodePdfNameHexEscapes(fsObj.dictText);
        const efRefs = extractEmbeddedFileRefs(fsObj.dictText);

        // If /Type /Filespec has no /EF, or /EF has no resolvable indirect stream ref, fail closed.
        if (efRefs.length === 0) {
            return { safe: false, reason: 'PDF contains an embedded file specification that cannot be verified as XML' };
        }

        const ufName = parsePdfStringValue(fsObj.dictText, 'UF');
        const fName = parsePdfStringValue(fsObj.dictText, 'F');
        const filename = (ufName ?? fName ?? '').trim();

        if (!filename || !filename.toLowerCase().endsWith('.xml')) {
            return { safe: false, reason: 'PDF contains a non-XML embedded file' };
        }

        for (const refId of efRefs) {
            const embeddedObj = objects.get(refId);
            if (!embeddedObj || !embeddedObj.rawStream) {
                return { safe: false, reason: 'PDF embedded file stream could not be resolved' };
            }

            const embDecodedDict = decodePdfNameHexEscapes(embeddedObj.dictText);
            if (hasPdfNameKey(embDecodedDict, 'Subtype')) {
                // Capture raw token BEFORE hex-decoding so `#2F` (/) in `text#2Fxml` is not truncated at `/`.
                const rawSubtypeMatch = embeddedObj.dictText.match(/\/Subtype\s*\/([^\s/<>\[\]()%{}]+)/);
                if (!rawSubtypeMatch) {
                    return { safe: false, reason: 'PDF embedded file has malformed /Subtype' };
                }
                const decodedSubtype = rawSubtypeMatch[1].replace(/#([0-9a-fA-F]{2})/g, (_m, hex: string) =>
                    String.fromCharCode(parseInt(hex, 16))
                );
                const normalizedSubtype = decodedSubtype.split(';')[0].trim().toLowerCase();
                if (!ALLOWED_XML_SUBTYPES.has(normalizedSubtype)) {
                    return { safe: false, reason: `PDF contains embedded file with disallowed MIME type (${normalizedSubtype})` };
                }
            }

            const budget = Math.min(MAX_XML_DECOMPRESSED_BYTES, MAX_XML_TOTAL_DECOMPRESSED_BYTES - totalXmlBytes);
            if (budget <= 0) {
                return { safe: false, reason: 'Embedded XML invoice metadata exceeds safety limit' };
            }

            let xmlBytes: Uint8Array;
            try {
                xmlBytes = await decodeStreamBytes(embeddedObj, budget);
            } catch {
                return { safe: false, reason: 'PDF embedded XML stream could not be safely decoded' };
            }

            totalXmlBytes += xmlBytes.byteLength;
            const xmlResult = validateXmlContent(xmlBytes);
            if (!xmlResult.safe) {
                return xmlResult;
            }
            verifiedCount++;
        }

        // Guard against /EmbeddedFiles referencing an external/unknown key with malformed /EF dict
        if (!hasPdfNameKey(decodedDict, 'EF')) {
            return { safe: false, reason: 'PDF contains an embedded file without /EF dictionary' };
        }
    }

    if (verifiedCount === 0) {
        return { safe: false, reason: 'PDF contains unverified embedded file metadata' };
    }

    return { safe: true };
}
