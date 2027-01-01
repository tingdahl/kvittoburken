import { AuthManager } from "./core/auth.js";
import { getCapabilities } from "./core/capabilities.js";
import { createClientLogger } from "./core/client_logger.js";
import { I18n } from "./core/i18n.js";
import { fetchSignedUrlData, escapeHtml } from "./core/utils.js";
import { files } from "./proto/compiled_proto.js";
import { getCompanyApiPath, HTTP_EVENT_CLICK } from "./core/common.js";

function inferMimeTypeFromFileName(fileName: string): string {
    const lower = fileName.toLowerCase();
    if (lower.endsWith('.pdf')) return 'application/pdf';
    if (lower.endsWith('.png')) return 'image/png';
    if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg';
    if (lower.endsWith('.webp')) return 'image/webp';
    if (lower.endsWith('.gif')) return 'image/gif';
    if (lower.endsWith('.bmp')) return 'image/bmp';
    if (lower.endsWith('.svg')) return 'image/svg+xml';
    return '';
}

async function initViewer() {
    let authManager: AuthManager | null = null;
    const clientLogger = createClientLogger({
        getToken: async () => (authManager ? authManager.getIdToken() : null),
    });
    clientLogger.start();

    const loaderEl = document.getElementById('viewfile-loader');
    const errorEl = document.getElementById('viewfile-error');
    const errorTitleEl = document.getElementById('error-title');
    const errorMsgEl = document.getElementById('error-message');
    const contentEl = document.getElementById('viewfile-content');
    const titleEl = document.getElementById('doc-title');
    const downloadBtn = document.getElementById('doc-download-btn') as HTMLAnchorElement | null;

    function showError(title: string, message: string) {
        if (loaderEl) loaderEl.style.display = 'none';
        if (contentEl) contentEl.style.display = 'none';
        if (errorEl) {
            errorEl.style.display = 'flex';
            if (errorTitleEl) errorTitleEl.textContent = title;
            if (errorMsgEl) errorMsgEl.textContent = message;
        }
    }

    try {
        await I18n.load();

        // 1. Extract companyId and fileId from query parameters
        const urlParams = new URLSearchParams(window.location.search);
        const companyId = urlParams.get('company');
        const fileId = urlParams.get('file');

        if (!companyId || !fileId) {
            showError("Ogiltig fil-länk", "Företags-ID eller fil-ID saknas i adressen.");
            return;
        }

        // 2. Authenticate user session
        authManager = new AuthManager((msg) => {
            showError("Inloggningsfel", msg || "Kunde inte verifiera inloggning.");
        });
        await authManager.init();

        if (!(await authManager.establishSession())) {
            showError("Inloggning krävs", "Du måste vara inloggad för att kunna visa denna fil. Vänligen logga in i Kvittoburken först.");
            return;
        }
        if (getCapabilities().mode === 'server') {
            clientLogger.setReady(true);
        }

        const authHeaders = await authManager.getAuthHeaders();

        // 3. Fetch file name and metadata from catalog
        let fileName = 'Dokument';
        try {
            const catalogBuffer = await fetchSignedUrlData(getCompanyApiPath(companyId, 'files'), {
                headers: authHeaders
            });
            const catalog = files.FilesCatalogProto.decode(new Uint8Array(catalogBuffer));
            const fileMeta = catalog.files?.find(f => String(f.fileId) === String(fileId));
            if (fileMeta?.name) {
                fileName = fileMeta.name;
            }
        } catch (e) {
            console.warn("Could not retrieve file name from catalog:", e);
        }

        document.title = `${fileName} - Kvittoburken`;
        if (titleEl) titleEl.textContent = fileName;

        // 4. Request pre-signed S3 download URL
        const downloadRes = await fetch(getCompanyApiPath(companyId, `files/${fileId}/download`), {
            headers: authHeaders
        });

        if (!downloadRes.ok) {
            if (downloadRes.status === 403 || downloadRes.status === 401) {
                showError("Åtkomst nekad", "Du har inte behörighet att visa denna fil.");
            } else if (downloadRes.status === 404) {
                showError("Filen hittades inte", "Den begärda filen finns inte eller har tagits bort.");
            } else {
                showError("Kunde inte hämta fil", "Ett serverfel uppstod vid hämtning av fillänken.");
            }
            return;
        }

        const downloadData = await downloadRes.json();
        const signedUrl: string = downloadData.url;

        if (!signedUrl) {
            showError("Kunde inte hämta fil", "Ingen fillänk returnerades från servern.");
            return;
        }

        // 5. Fetch file into memory (Blob) so rendering and downloading work seamlessly without expiration
        let blobUrl: string;
        try {
            const fileRes = await fetch(signedUrl);
            if (!fileRes.ok) {
                if (fileRes.status === 404) {
                    showError(
                        "Filen saknas i lagringen",
                        "Fildatan hittades inte (uppladdningen kan ha avbrutits). Ta bort filen från inkorgen och ladda upp den igen."
                    );
                } else {
                    showError("Kunde inte hämta fildata", "Lagringsservern nekade åtkomst till fildatan.");
                }
                return;
            }
            const rawBlob = await fileRes.blob();
            const inferredMime = inferMimeTypeFromFileName(fileName);
            const fileBlob = (!rawBlob.type || rawBlob.type === 'application/octet-stream') && inferredMime
                ? new Blob([rawBlob], { type: inferredMime })
                : rawBlob;
            blobUrl = URL.createObjectURL(fileBlob);
        } catch (e: any) {
            console.error("Failed to fetch file blob:", e);
            // Fallback to signedUrl if direct blob fetch fails
            blobUrl = signedUrl;
        }

        // Configure download button from in-memory copy
        if (downloadBtn) {
            downloadBtn.style.display = 'inline-flex';
            downloadBtn.onclick = (e) => {
                e.preventDefault();
                const a = document.createElement('a');
                a.href = blobUrl;
                a.download = fileName;
                document.body.appendChild(a);
                a.click();
                document.body.removeChild(a);
            };
        }

        // 6. Render document based on file type
        const lowerName = fileName.toLowerCase();
        const isPdf = lowerName.endsWith('.pdf');
        const isImage = /\.(jpe?g|png|webp|gif|bmp|svg)$/i.test(lowerName);

        if (loaderEl) loaderEl.style.display = 'none';
        if (errorEl) errorEl.style.display = 'none';
        if (contentEl) {
            contentEl.style.display = 'flex';
            contentEl.innerHTML = '';

            if (isPdf) {
                const iframe = document.createElement('iframe');
                iframe.className = 'viewfile-iframe';
                iframe.src = blobUrl;
                iframe.title = fileName;
                contentEl.appendChild(iframe);
            } else if (isImage) {
                const container = document.createElement('div');
                container.className = 'viewfile-image-container';
                const img = document.createElement('img');
                img.className = 'viewfile-img';
                img.src = blobUrl;
                img.alt = fileName;
                container.appendChild(img);
                contentEl.appendChild(container);
            } else {
                // Fallback for DOCX or other binary files
                const fallbackCard = document.createElement('div');
                fallbackCard.className = 'viewfile-fallback-card';
                fallbackCard.innerHTML = `
                    <div class="viewfile-fallback-icon">📁</div>
                    <h2>${escapeHtml(fileName)}</h2>
                    <p class="text-muted">Förhandsvisning stöds inte för denna filtyp i webbläsaren.</p>
                    <button class="viewfile-btn mt-2" id="fallback-download-btn">
                        <span>⬇️ Ladda ner och öppna filen</span>
                    </button>
                `;
                contentEl.appendChild(fallbackCard);

                const fallbackBtn = fallbackCard.querySelector('#fallback-download-btn');
                if (fallbackBtn) {
                    fallbackBtn.addEventListener(HTTP_EVENT_CLICK, () => {
                        const a = document.createElement('a');
                        a.href = blobUrl;
                        a.download = fileName;
                        document.body.appendChild(a);
                        a.click();
                        document.body.removeChild(a);
                    });
                }
            }
        }
    } catch (err: any) {
        console.error("Failed to load viewfile:", err);
        showError("Ett oväntat fel uppstod", err?.message || "Kunde inte ladda dokumentet.");
    }
}

document.addEventListener('DOMContentLoaded', initViewer);
