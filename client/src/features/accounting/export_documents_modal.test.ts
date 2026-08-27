import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { ExportDocumentsModal } from "./export_documents_modal.js";
import { files, accounting } from "../../proto/compiled_proto.js";

describe("ExportDocumentsModal", () => {
    let mockAccountingManager: any;
    let mockFilesManager: any;
    let mockCompanyManager: any;
    let downloadedFiles: { filename: string; blob: Blob }[] = [];

    beforeEach(() => {
        downloadedFiles = [];

        // Mock global fetch for downloading files from signed URLs
        global.fetch = vi.fn().mockImplementation((url: string) => {
            return Promise.resolve({
                ok: true,
                status: 200,
                arrayBuffer: () => Promise.resolve(new TextEncoder().encode(`Content for ${url}`).buffer)
            });
        });

        // Mock URL and Anchor download
        vi.spyOn(URL, "createObjectURL").mockImplementation(() => "blob:mock-url");
        vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
        vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
            downloadedFiles.push({
                filename: this.download,
                blob: new Blob([])
            });
        });

        mockFilesManager = {
            getFiles: vi.fn().mockResolvedValue([
                {
                    fileId: 101,
                    name: "kvitto_lunch.pdf",
                    sizeBytes: 15000,
                    reference: { type: files.ReferenceType.TRANSACTION, id: 20260001 }
                },
                {
                    fileId: 102,
                    name: "faktura_extra.jpg",
                    sizeBytes: 25000,
                    reference: { type: files.ReferenceType.TRANSACTION, id: 20260001 }
                },
                {
                    fileId: 103,
                    name: "gammalt_kvitto.pdf",
                    sizeBytes: 10000,
                    reference: { type: files.ReferenceType.TRANSACTION, id: 20250005 }
                }
            ]),
            getDownloadUrl: vi.fn().mockImplementation((fileId: number) => Promise.resolve(`https://storage/files/${fileId}`))
        };

        mockCompanyManager = {
            getCompanyId: vi.fn().mockReturnValue("comp-100"),
            getCompanyDetails: vi.fn().mockReturnValue({ id: 100, name: "Testbolag AB" }),
            getFilesManager: vi.fn().mockReturnValue(mockFilesManager)
        };

        mockAccountingManager = {
            companyManager: mockCompanyManager,
            getTransactions: vi.fn().mockResolvedValue([
                { transactionId: 20260001, dateId: 20260215, title: "Lunch" },
                { transactionId: 20250005, dateId: 20251110, title: "Gammal post" }
            ])
        };
    });

    afterEach(() => {
        document.querySelectorAll(".export-doc-modal-overlay").forEach(el => el.remove());
        vi.restoreAllMocks();
    });

    it("exports and renames transaction files for selected year", async () => {
        const modal = new ExportDocumentsModal(mockAccountingManager, 2026);
        await modal.run();

        // 2026 has 2 files attached to tx 20260001 -> 20260001-01.pdf and 20260001-02.jpg
        expect(mockFilesManager.getDownloadUrl).toHaveBeenCalledWith(101);
        expect(mockFilesManager.getDownloadUrl).toHaveBeenCalledWith(102);
        expect(mockFilesManager.getDownloadUrl).not.toHaveBeenCalledWith(103); // 2025 file excluded

        expect(downloadedFiles.length).toBe(1);
        expect(downloadedFiles[0].filename).toMatch(/^underlag_comp-100_2026_\d{8}_\d{6}\.zip$/);
    });

    it("exports all files across all years when year is 0", async () => {
        const modal = new ExportDocumentsModal(mockAccountingManager, 0);
        await modal.run();

        expect(mockFilesManager.getDownloadUrl).toHaveBeenCalledWith(101);
        expect(mockFilesManager.getDownloadUrl).toHaveBeenCalledWith(102);
        expect(mockFilesManager.getDownloadUrl).toHaveBeenCalledWith(103);

        expect(downloadedFiles.length).toBe(1);
        expect(downloadedFiles[0].filename).toMatch(/^underlag_comp-100_all_\d{8}_\d{6}\.zip$/);
    });

    it("shows friendly empty state when no documents are attached to year's transactions", async () => {
        mockFilesManager.getFiles.mockResolvedValue([]);

        const modal = new ExportDocumentsModal(mockAccountingManager, 2026);
        await modal.run();

        expect(downloadedFiles.length).toBe(0);
        const overlay = document.querySelector(".export-doc-modal-overlay");
        expect(overlay).toBeTruthy();
        expect(overlay?.textContent).toContain("EXPORT_DOCUMENTS_NO_FILES");
    });
});
