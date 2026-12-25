import { describe, it, expect, vi, beforeEach } from "vitest";
import { uploadToSignedUrl, fetchSignedUrlData, dateStringFromDateNumber, getCurrencyString, getTransactionYear, getTransactionNumber, formatTransactionId } from "./utils.js";

describe("utils - date & currency formatting", () => {
    it("formats date numbers correctly", () => {
        expect(dateStringFromDateNumber(20260901)).toBe("2026-09-01");
        expect(dateStringFromDateNumber(20261231)).toBe("2026-12-31");
    });

    it("formats currency correctly", () => {
        const str = getCurrencyString(15050);
        expect(str).toContain("150,50");
        expect(str).toContain("kr");
    });

    it("extracts transaction year and sequence number", () => {
        expect(getTransactionYear(20260001)).toBe(2026);
        expect(getTransactionNumber(20260001)).toBe(1);
        expect(getTransactionYear(20260123)).toBe(2026);
        expect(getTransactionNumber(20260123)).toBe(123);
        expect(getTransactionYear(202612345)).toBe(2026);
        expect(getTransactionNumber(202612345)).toBe(12345);
    });

    it("formats transaction IDs as YYYY-<number>", () => {
        expect(formatTransactionId(20260001)).toBe("2026-1");
        expect(formatTransactionId(20260123)).toBe("2026-123");
        expect(formatTransactionId(202612345)).toBe("2026-12345");
        expect(formatTransactionId(42)).toBe("42");
        expect(formatTransactionId(0)).toBe("-");
        expect(formatTransactionId(null)).toBe("-");
        expect(formatTransactionId(undefined)).toBe("-");
    });
});

describe("utils - uploadToSignedUrl & fetchSignedUrlData with checksums", () => {
    beforeEach(() => {
        vi.restoreAllMocks();
    });

    it("computes SHA-256 and includes x-amz-checksum-sha256 header on upload", async () => {
        let sentHeaders: Record<string, string> = {};
        let sentMethod = "";

        global.fetch = vi.fn().mockImplementation(async (url: string, init?: RequestInit) => {
            sentMethod = init?.method || "";
            sentHeaders = init?.headers as Record<string, string>;
            return new Response(null, { status: 200, statusText: "OK" });
        });

        const data = new TextEncoder().encode("Hello, Checksum World!");
        await uploadToSignedUrl("https://storage.example.com/upload-url", data, "text/plain");

        expect(sentMethod).toBe("PUT");
        expect(sentHeaders["Content-Type"]).toBe("text/plain");
        expect(sentHeaders["x-amz-checksum-sha256"]).toBeDefined();
        expect(typeof sentHeaders["x-amz-checksum-sha256"]).toBe("string");
        expect(sentHeaders["x-amz-checksum-sha256"].length).toBeGreaterThan(10);
    });

    it("materializes Blob/File bodies to ArrayBuffer before calling fetch", async () => {
        let sentBody: unknown;
        let sentHeaders: Record<string, string> = {};

        global.fetch = vi.fn().mockImplementation(async (_url: string, init?: RequestInit) => {
            sentBody = init?.body;
            sentHeaders = init?.headers as Record<string, string>;
            return new Response(null, { status: 200, statusText: "OK" });
        });

        const pdfBlob = new Blob([new Uint8Array([0x25, 0x50, 0x44, 0x46])], { type: "application/pdf" });
        await uploadToSignedUrl("/_storage/companies/1/files/1", pdfBlob, pdfBlob.type);

        expect(sentBody instanceof ArrayBuffer).toBe(true);
        expect((sentBody as ArrayBuffer).byteLength).toBe(4);
        expect(sentHeaders["Content-Type"]).toBe("application/pdf");
        expect(sentHeaders["x-amz-checksum-sha256"]).toBeDefined();
    });

    it("omits x-amz-checksum-sha256 for AWS SigV4 presigned URLs that do not sign it", async () => {
        let sentBody: unknown;
        let sentHeaders: Record<string, string> = {};

        global.fetch = vi.fn().mockImplementation(async (_url: string, init?: RequestInit) => {
            sentBody = init?.body;
            sentHeaders = init?.headers as Record<string, string>;
            return new Response(null, { status: 200, statusText: "OK" });
        });

        const url = "https://s3.nl-ams.scw.cloud/kvittoburken-test-appdata-nl-ams/companies/1/files/1?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=key%2F20261225%2Fnl-ams%2Fs3%2Faws4_request&X-Amz-Date=20261225T081806Z&X-Amz-Expires=300&X-Amz-SignedHeaders=content-type%3Bhost&X-Amz-Signature=deadbeef";
        const pdfBlob = new Blob([new Uint8Array([0x25, 0x50, 0x44, 0x46])], { type: "application/pdf" });
        await uploadToSignedUrl(url, pdfBlob, "application/pdf");

        expect(sentBody instanceof ArrayBuffer).toBe(true);
        expect(sentHeaders["Content-Type"]).toBe("application/pdf");
        expect(sentHeaders["x-amz-checksum-sha256"]).toBeUndefined();
    });

    it("validates SHA-256 checksum on fetchSignedUrlData if header is provided", async () => {
        const payload = new TextEncoder().encode("Secure receipt content");
        const hashBuffer = await crypto.subtle.digest("SHA-256", payload);
        const hashBytes = new Uint8Array(hashBuffer);
        let binary = "";
        for (let i = 0; i < hashBytes.length; i++) {
            binary += String.fromCharCode(hashBytes[i]);
        }
        const validSha256 = btoa(binary);

        global.fetch = vi.fn().mockImplementation(async (url: string) => {
            if (url === "/api/v1/get-url") {
                return new Response(JSON.stringify({ url: "https://storage.example.com/download-url" }), {
                    status: 200,
                    headers: { "Content-Type": "application/json" }
                });
            }
            if (url === "https://storage.example.com/download-url") {
                return new Response(payload as unknown as BodyInit, {
                    status: 200,
                    headers: {
                        "x-amz-checksum-sha256": validSha256
                    }
                });
            }
            return new Response(null, { status: 404 });
        });

        const buffer = await fetchSignedUrlData("/api/v1/get-url");
        expect(Array.from(new Uint8Array(buffer))).toEqual(Array.from(payload));
    });

    it("throws error if downloaded SHA-256 checksum mismatches", async () => {
        const payload = new TextEncoder().encode("Corrupted content");

        global.fetch = vi.fn().mockImplementation(async (url: string) => {
            if (url === "/api/v1/get-url") {
                return new Response(JSON.stringify({ url: "https://storage.example.com/download-url" }), {
                    status: 200,
                    headers: { "Content-Type": "application/json" }
                });
            }
            if (url === "https://storage.example.com/download-url") {
                return new Response(payload as unknown as BodyInit, {
                    status: 200,
                    headers: {
                        "x-amz-checksum-sha256": "invalid-tampered-checksum=="
                    }
                });
            }
            return new Response(null, { status: 404 });
        });

        await expect(fetchSignedUrlData("/api/v1/get-url")).rejects.toThrow(/checksum mismatch/);
    });
});
