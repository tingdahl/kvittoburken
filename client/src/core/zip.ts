/**
 * Zero-dependency ZIP archive builder using standard ZIP format specification.
 */

// Pre-computed CRC32 lookup table
const CRC32_TABLE = new Uint32Array(256);
for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) {
        c = (c & 1) ? (0xEDB88320 ^ (c >>> 1)) : (c >>> 1);
    }
    CRC32_TABLE[i] = c >>> 0;
}

export function calculateCrc32(data: Uint8Array): number {
    let crc = 0xFFFFFFFF;
    for (let i = 0; i < data.length; i++) {
        crc = (crc >>> 8) ^ CRC32_TABLE[(crc ^ data[i]) & 0xFF];
    }
    return (crc ^ 0xFFFFFFFF) >>> 0;
}

interface ZipEntry {
    name: string;
    nameBytes: Uint8Array;
    data: Uint8Array;
    crc32: number;
    dosTime: number;
    dosDate: number;
    offset: number;
}

export class ZipWriter {
    private entries: ZipEntry[] = [];
    private totalUncompressedSize = 0;

    /**
     * Converts a JavaScript Date to MS-DOS date and time format.
     */
    private static toDosDateTime(d: Date): { dosTime: number; dosDate: number } {
        const year = d.getFullYear();
        const dosYear = year >= 1980 ? year - 1980 : 0;
        const dosMonth = d.getMonth() + 1;
        const dosDay = d.getDate();
        const dosDate = (dosYear << 9) | (dosMonth << 5) | dosDay;

        const dosHours = d.getHours();
        const dosMinutes = d.getMinutes();
        const dosSeconds = Math.floor(d.getSeconds() / 2);
        const dosTime = (dosHours << 11) | (dosMinutes << 5) | dosSeconds;

        return { dosTime, dosDate };
    }

    /**
     * Adds a file to the ZIP archive.
     */
    public addFile(name: string, content: Uint8Array | ArrayBuffer | string, date: Date = new Date()): void {
        let dataBytes: Uint8Array;
        if (typeof content === 'string') {
            dataBytes = new TextEncoder().encode(content);
        } else if (content instanceof ArrayBuffer) {
            dataBytes = new Uint8Array(content);
        } else {
            dataBytes = content;
        }

        const nameBytes = new TextEncoder().encode(name);
        const crc = calculateCrc32(dataBytes);
        const { dosTime, dosDate } = ZipWriter.toDosDateTime(date);

        this.entries.push({
            name,
            nameBytes,
            data: dataBytes,
            crc32: crc,
            dosTime,
            dosDate,
            offset: 0 // populated on build
        });

        this.totalUncompressedSize += dataBytes.length;
    }

    /**
     * Returns total raw bytes added so far.
     */
    public getCurrentSize(): number {
        return this.totalUncompressedSize;
    }

    /**
     * Returns number of files added.
     */
    public getFileCount(): number {
        return this.entries.length;
    }

    /**
     * Resets the writer to start a fresh volume.
     */
    public reset(): void {
        this.entries = [];
        this.totalUncompressedSize = 0;
    }

    /**
     * Assembles all entries into an application/zip Blob.
     */
    public build(): Blob {
        const chunks: Uint8Array[] = [];
        let currentOffset = 0;

        // 1. Write Local File Headers + Data
        for (const entry of this.entries) {
            entry.offset = currentOffset;

            const header = new Uint8Array(30 + entry.nameBytes.length);
            const view = new DataView(header.buffer);

            view.setUint32(0, 0x04034b50, true); // Local file header signature
            view.setUint16(4, 20, true);         // Version needed (2.0)
            view.setUint16(6, 0x0800, true);     // General purpose bit flag (UTF-8 filename flag)
            view.setUint16(8, 0, true);          // Compression method (0 = store)
            view.setUint16(10, entry.dosTime, true);
            view.setUint16(12, entry.dosDate, true);
            view.setUint32(14, entry.crc32, true);
            view.setUint32(18, entry.data.length, true); // Compressed size
            view.setUint32(22, entry.data.length, true); // Uncompressed size
            view.setUint16(26, entry.nameBytes.length, true); // Filename length
            view.setUint16(28, 0, true);                 // Extra field length

            header.set(entry.nameBytes, 30);

            chunks.push(header);
            chunks.push(entry.data);

            currentOffset += header.length + entry.data.length;
        }

        const centralDirStartOffset = currentOffset;

        // 2. Write Central Directory Headers
        let centralDirSize = 0;
        for (const entry of this.entries) {
            const cdHeader = new Uint8Array(46 + entry.nameBytes.length);
            const view = new DataView(cdHeader.buffer);

            view.setUint32(0, 0x02014b50, true); // Central directory header signature
            view.setUint16(4, 20, true);         // Version made by (2.0)
            view.setUint16(6, 20, true);         // Version needed (2.0)
            view.setUint16(8, 0x0800, true);     // General purpose bit flag (UTF-8)
            view.setUint16(10, 0, true);         // Compression method (0 = store)
            view.setUint16(12, entry.dosTime, true);
            view.setUint16(14, entry.dosDate, true);
            view.setUint32(16, entry.crc32, true);
            view.setUint32(20, entry.data.length, true); // Compressed size
            view.setUint32(24, entry.data.length, true); // Uncompressed size
            view.setUint16(28, entry.nameBytes.length, true); // Filename length
            view.setUint16(30, 0, true);         // Extra field length
            view.setUint16(32, 0, true);         // File comment length
            view.setUint16(34, 0, true);         // Disk number start
            view.setUint16(36, 0, true);         // Internal file attributes
            view.setUint32(38, 0, true);         // External file attributes
            view.setUint32(42, entry.offset, true); // Relative offset of local header

            cdHeader.set(entry.nameBytes, 46);

            chunks.push(cdHeader);
            centralDirSize += cdHeader.length;
        }

        // 3. Write End of Central Directory Record (EOCD)
        const eocd = new Uint8Array(22);
        const eocdView = new DataView(eocd.buffer);

        eocdView.setUint32(0, 0x06054b50, true); // EOCD signature
        eocdView.setUint16(4, 0, true);          // Number of this disk
        eocdView.setUint16(6, 0, true);          // Disk where central directory starts
        eocdView.setUint16(8, this.entries.length, true);  // Number of central directory records on this disk
        eocdView.setUint16(10, this.entries.length, true); // Total number of central directory records
        eocdView.setUint32(12, centralDirSize, true);      // Size of central directory
        eocdView.setUint32(16, centralDirStartOffset, true); // Offset of start of central directory
        eocdView.setUint16(20, 0, true);         // Comment length

        chunks.push(eocd);

        return new Blob(chunks as any[], { type: 'application/zip' });
    }

    /**
     * Builds and initiates a browser download of the ZIP file.
     */
    public download(filename: string): void {
        const blob = this.build();
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = filename;
        document.body.appendChild(a);
        a.click();
        a.remove();
        URL.revokeObjectURL(url);
    }
}
