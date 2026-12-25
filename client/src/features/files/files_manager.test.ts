import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { FilesManager } from "./files_manager.js";
import { common, files } from "../../proto/compiled_proto.js";
import * as utils from "../../core/utils.js";
import * as thumbUtils from "./thumbnail_utils.js";
import * as fileOptimizer from "./file_optimizer.js";
import { I18n } from "../../core/i18n.js";

function encodeApiError(errorKey: string, error: string): ArrayBuffer {
    const encoded = common.ApiError.encode(common.ApiError.create({ errorKey, error })).finish();
    const copy = new Uint8Array(encoded.byteLength);
    copy.set(encoded);
    return copy.buffer;
}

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

    it("uses optimized file name, size, and type for upload and returned metadata", async () => {
        const originalFile = new File([new Uint8Array(4 * 1024 * 1024)], "scan.png", { type: "image/png" });
        const optimizedFile = new File([new Uint8Array(250_000)], "scan.jpg", { type: "image/jpeg" });

        vi.spyOn(fileOptimizer, "optimizeReceiptFileForUpload").mockResolvedValue(optimizedFile);
        vi.spyOn(thumbUtils, "generateMicroThumbnail").mockResolvedValue(null);
        const uploadSpy = vi.spyOn(utils, "uploadToSignedUrl").mockResolvedValue({ ok: true } as Response);

        const fetchMock = vi.fn()
            .mockResolvedValueOnce({
                ok: true,
                arrayBuffer: async () => encodeRequestUploadResponse(12, `/_storage/companies/${companyId}/files/12`),
            })
            .mockResolvedValueOnce({ ok: true });
        vi.stubGlobal("fetch", fetchMock);

        const meta = await manager.uploadFile(originalFile);

        const reqBody = fetchMock.mock.calls[0][1].body as ArrayBuffer;
        const decodedReq = files.RequestFileUploadRequestProto.decode(new Uint8Array(reqBody));
        expect(decodedReq.name).toBe("scan.jpg");
        expect(Number(decodedReq.sizeBytes)).toBe(250_000);

        expect(uploadSpy).toHaveBeenCalledWith(
            `/_storage/companies/${companyId}/files/12`,
            optimizedFile,
            "image/jpeg"
        );
        expect(meta.name).toBe("scan.jpg");
        expect(Number(meta.sizeBytes)).toBe(250_000);
    });

    it("fails fast without network calls when image or PDF exceeds size limits after optimization", async () => {
        vi.spyOn(I18n, "t").mockImplementation((key: string) => `translated:${key}`);
        const fetchMock = vi.fn();
        vi.stubGlobal("fetch", fetchMock);

        const bigImg = new File([new Uint8Array(fileOptimizer.MAX_IMAGE_UPLOAD_BYTES + 1)], "huge.jpg", { type: "image/jpeg" });
        vi.spyOn(fileOptimizer, "optimizeReceiptFileForUpload").mockResolvedValueOnce(bigImg);
        await expect(manager.uploadFile(bigImg)).rejects.toThrow("translated:ERROR_IMAGE_TOO_LARGE");

        const bigPdf = new File([new Uint8Array(fileOptimizer.MAX_PDF_UPLOAD_BYTES + 1)], "huge.pdf", { type: "application/pdf" });
        vi.spyOn(fileOptimizer, "optimizeReceiptFileForUpload").mockResolvedValueOnce(bigPdf);
        await expect(manager.uploadFile(bigPdf)).rejects.toThrow("translated:ERROR_PDF_TOO_LARGE");

        expect(fetchMock).not.toHaveBeenCalled();
    });

    it("decodes protobuf ApiError on 422 request-upload and 413 confirm responses", async () => {
        vi.spyOn(I18n, "t").mockImplementation((key: string) => `translated:${key}`);
        vi.spyOn(thumbUtils, "generateMicroThumbnail").mockResolvedValue(null);
        vi.spyOn(utils, "uploadToSignedUrl").mockResolvedValue({ ok: true } as Response);

        const file = new File(["%PDF-1.4"], "kvitto.pdf", { type: "application/pdf" });
        vi.spyOn(fileOptimizer, "optimizeReceiptFileForUpload").mockResolvedValue(file);

        // 422 on request-upload
        const fetchMock422 = vi.fn().mockResolvedValueOnce({
            ok: false,
            status: 422,
            headers: new Headers({ "Content-Type": "application/x-protobuf" }),
            arrayBuffer: async () => encodeApiError("ERROR_PDF_TOO_LARGE", "PDF too large"),
        });
        vi.stubGlobal("fetch", fetchMock422);
        await expect(manager.uploadFile(file)).rejects.toThrow("translated:ERROR_PDF_TOO_LARGE");

        // 413 on confirm
        const fetchMock413 = vi.fn()
            .mockResolvedValueOnce({
                ok: true,
                arrayBuffer: async () => encodeRequestUploadResponse(15, `/_storage/companies/${companyId}/files/15`),
            })
            .mockResolvedValueOnce({
                ok: false,
                status: 413,
                headers: new Headers({ "Content-Type": "application/x-protobuf" }),
                arrayBuffer: async () => encodeApiError("ERROR_UPLOAD_SIZE_EXCEEDED", "Too large"),
            })
            .mockResolvedValueOnce({ ok: true });
        vi.stubGlobal("fetch", fetchMock413);
        await expect(manager.uploadFile(file)).rejects.toThrow("translated:ERROR_UPLOAD_SIZE_EXCEEDED");
    });
});
