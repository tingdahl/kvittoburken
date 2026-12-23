import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { FilesManager } from "./files_manager.js";
import { files } from "../../proto/compiled_proto.js";
import * as utils from "../../core/utils.js";
import * as thumbUtils from "./thumbnail_utils.js";

function encodeRequestUploadResponse(fileId: number, uploadUrl: string): ArrayBuffer {
    const encoded = files.RequestFileUploadResponseProto.encode(
        files.RequestFileUploadResponseProto.create({ fileId, uploadUrl })
    ).finish();
    const copy = new Uint8Array(encoded.byteLength);
    copy.set(encoded);
    return copy.buffer;
}

function encodeCatalogResponse(entries: files.IFileMetadataProto[]): ArrayBuffer {
    const encoded = files.FilesCatalogProto.encode(
        files.FilesCatalogProto.create({ files: entries })
    ).finish();
    const copy = new Uint8Array(encoded.byteLength);
    copy.set(encoded);
    return copy.buffer;
}

describe("FilesManager", () => {
    const companyId = 244865935206287;
    let companyManager: any;
    let manager: FilesManager;

    beforeEach(() => {
        vi.restoreAllMocks();
        companyManager = {
            getCompanyDetails: () => ({ id: companyId }),
            setAuthorizationHeaders: vi.fn(async (h: Record<string, string>) => ({ ...h })),
        };
        manager = new FilesManager(companyManager);
    });

    afterEach(() => {
        vi.unstubAllGlobals();
    });

    it("uploads and confirms file, returning READY metadata", async () => {
        vi.spyOn(thumbUtils, "generateMicroThumbnail").mockResolvedValue(null);
        const uploadSpy = vi.spyOn(utils, "uploadToSignedUrl").mockResolvedValue({ ok: true } as Response);

        const fetchMock = vi.fn()
            .mockResolvedValueOnce({
                ok: true,
                arrayBuffer: async () => encodeRequestUploadResponse(7, `/_storage/companies/${companyId}/files/7`),
            })
            .mockResolvedValueOnce({
                ok: true,
            });
        vi.stubGlobal("fetch", fetchMock);

        const file = new File(["%PDF-1.4"], "kvitto.pdf", { type: "application/pdf" });
        const meta = await manager.uploadFile(file);

        expect(meta.fileId).toBe(7);
        expect(meta.status).toBe(files.FileStatus.FILE_STATUS_READY);
        expect(uploadSpy).toHaveBeenCalledWith(
            `/_storage/companies/${companyId}/files/7`,
            file,
            "application/pdf"
        );
        expect(fetchMock).toHaveBeenCalledTimes(2);
        expect(fetchMock).toHaveBeenNthCalledWith(
            2,
            `/api/v1/companies/${companyId}/files/7/confirm`,
            expect.objectContaining({ method: "POST" })
        );
    });

    it("deletes allocated catalog entry if binary upload to signed URL fails", async () => {
        vi.spyOn(thumbUtils, "generateMicroThumbnail").mockResolvedValue(null);
        const uploadSpy = vi.spyOn(utils, "uploadToSignedUrl").mockRejectedValue(new Error("PUT failed"));

        const fetchMock = vi.fn()
            .mockResolvedValueOnce({
                ok: true,
                arrayBuffer: async () => encodeRequestUploadResponse(2, `/_storage/companies/${companyId}/files/2`),
            })
            .mockResolvedValueOnce({
                ok: true,
            });
        vi.stubGlobal("fetch", fetchMock);

        const file = new File(["%PDF-1.4"], "kvitto.pdf", { type: "application/pdf" });

        await expect(manager.uploadFile(file)).rejects.toThrow("PUT failed");

        expect(uploadSpy).toHaveBeenCalledWith(
            `/_storage/companies/${companyId}/files/2`,
            file,
            "application/pdf"
        );
        expect(fetchMock).toHaveBeenCalledTimes(2);
        expect(fetchMock).toHaveBeenNthCalledWith(
            2,
            `/api/v1/companies/${companyId}/files/2`,
            expect.objectContaining({ method: "DELETE" })
        );
    });

    it("deletes allocated catalog entry if confirm endpoint returns non-OK", async () => {
        vi.spyOn(thumbUtils, "generateMicroThumbnail").mockResolvedValue(null);
        vi.spyOn(utils, "uploadToSignedUrl").mockResolvedValue({ ok: true } as Response);

        const fetchMock = vi.fn()
            .mockResolvedValueOnce({
                ok: true,
                arrayBuffer: async () => encodeRequestUploadResponse(5, `/_storage/companies/${companyId}/files/5`),
            })
            .mockResolvedValueOnce({
                ok: false,
                status: 409,
                text: async () => "Uploaded file data not found in storage",
            })
            .mockResolvedValueOnce({
                ok: true,
            });
        vi.stubGlobal("fetch", fetchMock);

        const file = new File(["%PDF-1.4"], "kvitto.pdf", { type: "application/pdf" });

        await expect(manager.uploadFile(file)).rejects.toThrow("Uploaded file data not found in storage");

        expect(fetchMock).toHaveBeenCalledTimes(3);
        expect(fetchMock).toHaveBeenNthCalledWith(
            2,
            `/api/v1/companies/${companyId}/files/5/confirm`,
            expect.objectContaining({ method: "POST" })
        );
        expect(fetchMock).toHaveBeenNthCalledWith(
            3,
            `/api/v1/companies/${companyId}/files/5`,
            expect.objectContaining({ method: "DELETE" })
        );
    });

    it("excludes FILE_STATUS_PENDING entries from getFiles and getUnassignedFiles", async () => {
        const catalogBuffer = encodeCatalogResponse([
            {
                fileId: 1,
                name: "legacy-ready.pdf",
                sizeBytes: 100,
                reference: { type: files.ReferenceType.UNASSIGNED, id: 0 },
            },
            {
                fileId: 2,
                name: "abandoned-pending.pdf",
                sizeBytes: 100,
                reference: { type: files.ReferenceType.UNASSIGNED, id: 0 },
                status: files.FileStatus.FILE_STATUS_PENDING,
            },
            {
                fileId: 3,
                name: "confirmed-linked.pdf",
                sizeBytes: 100,
                reference: { type: files.ReferenceType.TRANSACTION, id: 20260001 },
                status: files.FileStatus.FILE_STATUS_READY,
            },
        ]);

        vi.spyOn(utils, "fetchSignedUrlData").mockResolvedValue(catalogBuffer);

        const allReady = await manager.getFiles(true);
        expect(allReady.map(f => f.fileId)).toEqual([1, 3]);

        const unassigned = await manager.getUnassignedFiles(false);
        expect(unassigned.map(f => f.fileId)).toEqual([1]);
    });

    it("updates thumbnail via PUT protobuf and refreshes cached metadata", async () => {
        const catalogBuffer = encodeCatalogResponse([
            {
                fileId: 9,
                name: "emailed.pdf",
                sizeBytes: 250,
                reference: { type: files.ReferenceType.UNASSIGNED, id: 0 },
                status: files.FileStatus.FILE_STATUS_READY,
            },
        ]);
        vi.spyOn(utils, "fetchSignedUrlData").mockResolvedValue(catalogBuffer);
        await manager.getFiles(true);

        const fetchMock = vi.fn().mockResolvedValueOnce({ ok: true });
        vi.stubGlobal("fetch", fetchMock);

        const thumb = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
        await manager.updateFileThumbnail(9, thumb);

        expect(fetchMock).toHaveBeenCalledWith(
            `/api/v1/companies/${companyId}/files/9/thumbnail`,
            expect.objectContaining({
                method: "PUT",
                headers: expect.objectContaining({ "Content-Type": "application/x-protobuf" }),
            })
        );
        const bodyBuf = fetchMock.mock.calls[0][1].body as ArrayBuffer;
        const decoded = files.UpdateFileThumbnailRequestProto.decode(new Uint8Array(bodyBuf));
        expect(Array.from(decoded.thumbnail)).toEqual(Array.from(thumb));

        // Cache is updated in-place without triggering a catalog re-fetch/invalidation thrash
        const refreshed = await manager.getFiles(false);
        expect(Array.from(refreshed[0].thumbnail || [])).toEqual(Array.from(thumb));
    });
});
