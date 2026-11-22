import { accounting } from "../../proto/compiled_proto.js";
import { dateStringFromDateNumber, escapeHtml, getCurrencyString } from "../../core/utils.js";
import { I18n } from "../../core/i18n.js";
import { CLASS_HIDDEN, HTTP_EVENT_CLICK } from "../../core/common.js";
import { SieDocument, SieHandler, SieImportMode, SieImportPlan } from "./sie.js";
import type { AccountingManager } from "./accounting_manager.js";

interface ParsedSieFileEntry {
    fileName: string;
    doc: SieDocument;
    startDate: number;
    endDate: number;
}

export class ImportSieModal {
    private static instance: ImportSieModal | null = null;

    private modal: HTMLElement;
    private fileInput: HTMLInputElement;
    private modeSelect: HTMLSelectElement;
    private previewContainer: HTMLElement;
    private errorContainer: HTMLElement;
    private progressContainer: HTMLElement;
    private progressBarFill: HTMLElement;
    private progressStatusText: HTMLElement;
    private confirmBtn: HTMLButtonElement;
    private cancelBtn: HTMLButtonElement;
    private closeBtn: HTMLButtonElement;

    private accountingManager: AccountingManager | null = null;
    private onImported: (() => Promise<void> | void) | null = null;
    private parsedFiles: ParsedSieFileEntry[] = [];
    private currentPlans: { fileName: string; plan: SieImportPlan }[] = [];
    private isImporting = false;

    private constructor() {
        this.modal = document.getElementById('import-sie-modal')!;
        this.fileInput = document.getElementById('import-sie-file-input') as HTMLInputElement;
        this.modeSelect = document.getElementById('import-sie-mode-select') as HTMLSelectElement;
        this.previewContainer = document.getElementById('import-sie-preview-list')!;
        this.errorContainer = document.getElementById('import-sie-error')!;
        this.progressContainer = document.getElementById('import-sie-progress')!;
        this.progressBarFill = document.getElementById('import-sie-progress-bar-fill')!;
        this.progressStatusText = document.getElementById('import-sie-progress-text')!;
        this.confirmBtn = document.getElementById('import-sie-modal-confirm') as HTMLButtonElement;
        this.cancelBtn = document.getElementById('import-sie-modal-cancel') as HTMLButtonElement;
        this.closeBtn = document.getElementById('import-sie-modal-close') as HTMLButtonElement;

        this.bindEvents();
    }

    public static open(accountingManager: AccountingManager, onImported?: () => Promise<void> | void): void {
        if (!ImportSieModal.instance) {
            if (!document.getElementById('import-sie-modal')) {
                return;
            }
            ImportSieModal.instance = new ImportSieModal();
        }
        ImportSieModal.instance.show(accountingManager, onImported);
    }

    private bindEvents(): void {
        this.closeBtn.addEventListener(HTTP_EVENT_CLICK, () => this.close());
        this.cancelBtn.addEventListener(HTTP_EVENT_CLICK, () => this.close());
        this.modal.addEventListener(HTTP_EVENT_CLICK, (e) => {
            if (e.target === this.modal && !this.isImporting) {
                this.close();
            }
        });

        this.fileInput.addEventListener('change', () => {
            void this.handleFilesSelected();
        });

        this.modeSelect.addEventListener('change', () => {
            void this.recomputePlans();
        });

        this.confirmBtn.addEventListener(HTTP_EVENT_CLICK, () => {
            void this.runImport();
        });
    }

    private show(accountingManager: AccountingManager, onImported?: () => Promise<void> | void): void {
        this.accountingManager = accountingManager;
        this.onImported = onImported || null;
        this.parsedFiles = [];
        this.currentPlans = [];
        this.isImporting = false;

        this.fileInput.value = '';
        this.fileInput.disabled = false;
        this.modeSelect.value = 'replace_period';
        this.modeSelect.disabled = false;
        this.previewContainer.innerHTML = '';
        this.hideError();
        this.progressContainer.classList.add(CLASS_HIDDEN);
        this.confirmBtn.disabled = true;
        this.cancelBtn.disabled = false;
        this.closeBtn.disabled = false;

        this.modal.classList.remove(CLASS_HIDDEN);
    }

    private close(): void {
        if (this.isImporting) return;
        this.modal.classList.add(CLASS_HIDDEN);
    }

    private showError(message: string): void {
        this.errorContainer.textContent = message;
        this.errorContainer.classList.remove(CLASS_HIDDEN);
    }

    private hideError(): void {
        this.errorContainer.textContent = '';
        this.errorContainer.classList.add(CLASS_HIDDEN);
    }

    private async handleFilesSelected(): Promise<void> {
        this.hideError();
        this.parsedFiles = [];
        this.currentPlans = [];
        this.previewContainer.innerHTML = '';
        this.confirmBtn.disabled = true;

        const fileList = this.fileInput.files;
        if (!fileList || fileList.length === 0) {
            return;
        }

        const parsed: ParsedSieFileEntry[] = [];
        try {
            for (let i = 0; i < fileList.length; i++) {
                const file = fileList[i];
                const buffer = await file.arrayBuffer();
                const doc = SieHandler.parseSie4(buffer);
                const { startDate, endDate } = SieHandler.getDocumentPeriod(doc);
                parsed.push({
                    fileName: file.name,
                    doc,
                    startDate,
                    endDate,
                });
            }
        } catch (err) {
            const msg = err instanceof Error ? err.message : String(err);
            this.showError(`${I18n.t('IMPORT_SIE_PARSE_ERROR')}: ${msg}`);
            return;
        }

        // Sort multiple files chronologically by start date so multi-year imports flow in order
        parsed.sort((a, b) => a.startDate - b.startDate);
        this.parsedFiles = parsed;

        // Default mode from the first file's structure (4E vs 4I)
        if (parsed.length > 0) {
            const hasIbOrRar = parsed.some(f => f.doc.initialBalances.length > 0 || f.doc.financialYears.some(fy => fy.yearIndex === 0));
            this.modeSelect.value = hasIbOrRar ? 'replace_period' : 'append';
        }

        await this.recomputePlans();
    }

    private async recomputePlans(): Promise<void> {
        if (!this.accountingManager || this.parsedFiles.length === 0) {
            this.currentPlans = [];
            this.previewContainer.innerHTML = '';
            this.confirmBtn.disabled = true;
            return;
        }

        this.hideError();
        const accountingData = await this.accountingManager.getAccounting(false);
        const mergedAccounts = await this.accountingManager.getAccounts(false);
        const selectedMode = this.modeSelect.value as SieImportMode;

        // Simulate sequentially so multi-year imports (e.g. 2023 -> 2024 -> 2025 -> 2026)
        // accurately cross-check #IB 0 continuity across consecutive files.
        let simulatedState: accounting.IAccountingProto = accountingData;
        const simulatedAccounts: accounting.IAccountProto[] = [...mergedAccounts];
        const plans: { fileName: string; plan: SieImportPlan }[] = [];

        for (let i = 0; i < this.parsedFiles.length; i++) {
            const entry = this.parsedFiles[i];
            // For replace_all with multiple files, only the first file wipes everything;
            // subsequent files in the batch replace their own period.
            const effectiveMode: SieImportMode =
                selectedMode === 'replace_all' && i > 0 ? 'replace_period' : selectedMode;

            const plan = SieHandler.planImport(entry.doc, simulatedState, simulatedAccounts, effectiveMode);
            plans.push({ fileName: entry.fileName, plan });

            simulatedState = SieHandler.simulatePlan(simulatedState, plan);
            for (const acc of plan.accountsToCreate) {
                simulatedAccounts.push(acc);
            }
            for (const acc of plan.accountsToEnable) {
                const idx = simulatedAccounts.findIndex(a => a.number === acc.number);
                if (idx >= 0) simulatedAccounts[idx] = acc;
            }
        }

        this.currentPlans = plans;
        this.renderPreview();
    }

    private renderPreview(): void {
        if (this.currentPlans.length === 0) {
            this.previewContainer.innerHTML = '';
            this.confirmBtn.disabled = true;
            return;
        }

        let hasLockedConflict = false;
        const cardsHtml = this.currentPlans.map(({ fileName, plan }) => {
            if (plan.lockedConflict) hasLockedConflict = true;

            const periodStr = plan.startDate > 0
                ? `${dateStringFromDateNumber(plan.startDate)} – ${dateStringFromDateNumber(plan.endDate)}`
                : '-';

            const metaParts: string[] = [
                `${plan.verificationsToCreate.length} ${I18n.t('IMPORT_SIE_VERIFICATIONS')}`,
            ];
            if (plan.activeTransactionsToDelete.length > 0) {
                metaParts.push(
                    I18n.t('IMPORT_SIE_WILL_REPLACE', { count: String(plan.activeTransactionsToDelete.length) })
                );
            }
            if (plan.willUpdateInitialBalance) {
                metaParts.push(I18n.t('IMPORT_SIE_WILL_SET_IB'));
            }
            if (plan.accountsToCreate.length > 0) {
                metaParts.push(
                    I18n.t('IMPORT_SIE_ACCOUNTS_TO_CREATE', { count: String(plan.accountsToCreate.length) })
                );
            }

            let warningsHtml = '';
            if (plan.lockedConflict) {
                warningsHtml += `<div class="import-sie-alert import-sie-alert-error">${escapeHtml(I18n.t('IMPORT_SIE_LOCKED_CONFLICT'))}</div>`;
            }
            if (plan.balanceDiffs.length > 0) {
                const diffRows = plan.balanceDiffs.slice(0, 5).map(d =>
                    `<li>${escapeHtml(String(d.accountNumber))}: ${escapeHtml(getCurrencyString(d.expectedAmount))} → ${escapeHtml(getCurrencyString(d.sieAmount))} (${escapeHtml(getCurrencyString(d.diffAmount))})</li>`
                ).join('');
                const extraCount = plan.balanceDiffs.length > 5
                    ? `<li>+${plan.balanceDiffs.length - 5} ...</li>`
                    : '';
                warningsHtml += `
                    <div class="import-sie-alert import-sie-alert-warning">
                        <div>${escapeHtml(I18n.t('IMPORT_SIE_IB_MISMATCH_WARNING', { count: String(plan.balanceDiffs.length) }))}</div>
                        <ul class="import-sie-diff-list">${diffRows}${extraCount}</ul>
                    </div>
                `;
            }

            const companySubtitle = plan.sieDoc.companyName
                ? `<span class="import-sie-card-company">${escapeHtml(plan.sieDoc.companyName)}</span>`
                : '';

            return `
                <div class="import-sie-preview-card">
                    <div class="import-sie-card-header">
                        <strong class="import-sie-card-filename">${escapeHtml(fileName)}</strong>
                        <span class="import-sie-card-period">${escapeHtml(periodStr)}</span>
                    </div>
                    ${companySubtitle}
                    <div class="import-sie-card-meta">${escapeHtml(metaParts.join(' • '))}</div>
                    ${warningsHtml}
                </div>
            `;
        }).join('');

        this.previewContainer.innerHTML = cardsHtml;
        this.confirmBtn.disabled = hasLockedConflict || this.currentPlans.length === 0;
    }

    private async runImport(): Promise<void> {
        if (!this.accountingManager || this.parsedFiles.length === 0 || this.isImporting) return;

        this.isImporting = true;
        this.hideError();
        this.fileInput.disabled = true;
        this.modeSelect.disabled = true;
        this.confirmBtn.disabled = true;
        this.cancelBtn.disabled = true;
        this.closeBtn.disabled = true;
        this.progressContainer.classList.remove(CLASS_HIDDEN);

        const selectedMode = this.modeSelect.value as SieImportMode;

        try {
            // Re-plan sequentially against fresh server state, then submit atomically in one request
            let simulatedState = await this.accountingManager.getAccounting(true);
            const simulatedAccounts = [...(await this.accountingManager.getAccounts(false))];
            const plansToExecute: SieImportPlan[] = [];

            for (let i = 0; i < this.parsedFiles.length; i++) {
                const entry = this.parsedFiles[i];
                const effectiveMode: SieImportMode =
                    selectedMode === 'replace_all' && i > 0 ? 'replace_period' : selectedMode;

                const plan = SieHandler.planImport(entry.doc, simulatedState, simulatedAccounts, effectiveMode);
                if (plan.lockedConflict) {
                    throw new Error(I18n.t('IMPORT_SIE_LOCKED_CONFLICT'));
                }
                plansToExecute.push(plan);

                simulatedState = SieHandler.simulatePlan(simulatedState, plan);
                for (const acc of plan.accountsToCreate) simulatedAccounts.push(acc);
                for (const acc of plan.accountsToEnable) {
                    const idx = simulatedAccounts.findIndex(a => a.number === acc.number);
                    if (idx >= 0) simulatedAccounts[idx] = acc;
                }
            }

            const label = this.parsedFiles.length === 1
                ? this.parsedFiles[0].fileName
                : `${this.parsedFiles.length} SIE4`;
            this.updateProgress(label, 1, 1, 0, 1);

            await SieHandler.executeImport(plansToExecute, this.accountingManager, (step, totalSteps) => {
                this.updateProgress(label, 1, 1, step, totalSteps);
            });

            if (this.onImported) {
                await this.onImported();
            }

            this.isImporting = false;
            this.close();
        } catch (err) {
            const msg = err instanceof Error ? err.message : String(err);
            this.showError(`${I18n.t('IMPORT_SIE_FAILED')}: ${msg}`);
            this.isImporting = false;
            this.fileInput.disabled = false;
            this.modeSelect.disabled = false;
            this.confirmBtn.disabled = false;
            this.cancelBtn.disabled = false;
            this.closeBtn.disabled = false;
        }
    }

    private updateProgress(
        fileName: string,
        fileIndex: number,
        totalFiles: number,
        step: number,
        totalSteps: number
    ): void {
        const fileFraction = totalSteps > 0 ? step / totalSteps : 0;
        const overallPct = Math.min(100, Math.round(((fileIndex - 1 + fileFraction) / totalFiles) * 100));
        this.progressBarFill.style.width = `${overallPct}%`;
        this.progressStatusText.textContent = I18n.t('IMPORT_SIE_PROGRESS', {
            file: fileName,
            current: String(fileIndex),
            total: String(totalFiles),
            percent: String(overallPct),
        });
    }
}
