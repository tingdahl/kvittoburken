import { PanelHandler } from "../../core/pagemanager.js";
import { I18n } from "../../core/i18n.js";
import { CompanyManager, AuditEntry } from "./company_manager.js";
import { HTTP_EVENT_CLICK, CLASS_ACTIVE } from "../../core/common.js";

export class AuditPage extends PanelHandler {
    private companyManager: CompanyManager;
    private panelElement: HTMLElement | null = null;
    private auditEntries: AuditEntry[] = [];
    private selectedYear: number = 0; // 0 = all years
    private isTechnicalMode: boolean = false;
    private searchQuery: string = '';
    private selectedModule: string = 'ALL';
    private expandedRawJson: Set<string> = new Set();

    constructor(companyManager: CompanyManager) {
        super('audit-panel');
        this.companyManager = companyManager;
    }

    async init(): Promise<void> {
        await super.init();
        this.panelElement = document.getElementById(this.id);
    }

    async refresh(): Promise<void> {
        if (!this.panelElement) {
            this.panelElement = document.getElementById(this.id);
        }
        if (!this.panelElement) return;

        this.panelElement.innerHTML = `
            <div class="panel-header-row audit-header-row">
                <div>
                    <h1 data-i18n="AUDIT_LOG">${I18n.t('AUDIT_LOG')}</h1>
                    <p class="panel-subtitle" data-i18n="AUDIT_LOG_DESC">${I18n.t('AUDIT_LOG_DESC')}</p>
                </div>
                <div class="audit-header-actions">
                    <button type="button" id="audit-download-btn" class="btn btn-secondary btn-sm" title="${I18n.t('DOWNLOAD') || 'Ladda ner'}">
                        <span class="btn-icon">⬇</span> ${I18n.t('DOWNLOAD') || 'Ladda ner'}
                    </button>
                    <button type="button" id="audit-refresh-btn" class="btn btn-secondary btn-sm">
                        <span class="btn-icon">↻</span> ${I18n.t('REFRESH') || 'Uppdatera'}
                    </button>
                </div>
            </div>

            <div class="audit-controls-bar">
                <div class="audit-controls-left">
                    <!-- Year selector -->
                    <div class="control-group">
                        <label for="audit-year-select" class="control-label">${I18n.t('YEAR') || 'År'}:</label>
                        <select id="audit-year-select" class="report-year-select audit-year-select"></select>
                    </div>

                    <!-- Search filter -->
                    <div class="audit-search-wrapper">
                        <input type="text" id="audit-search-input" class="search-input" 
                               placeholder="${I18n.t('AUDIT_FILTER_PLACEHOLDER')}" value="${this.escapeHtml(this.searchQuery)}">
                    </div>
                </div>

                <div class="audit-controls-right">
                    <!-- Functional vs Technical Mode Slider -->
                    <div class="audit-mode-slider-container">
                        <span class="mode-label ${!this.isTechnicalMode ? CLASS_ACTIVE : ''}" id="mode-functional-label">
                            👤 ${I18n.t('AUDIT_FUNCTIONAL_MODE')}
                        </span>
                        <label class="switch audit-switch" title="Växla mellan funktionellt och tekniskt läge">
                            <input type="checkbox" id="audit-mode-slider" ${this.isTechnicalMode ? 'checked' : ''}>
                            <span class="slider round"></span>
                        </label>
                        <span class="mode-label ${this.isTechnicalMode ? CLASS_ACTIVE : ''}" id="mode-technical-label">
                            ⚙️ ${I18n.t('AUDIT_TECHNICAL_MODE')}
                        </span>
                    </div>
                </div>
            </div>

            <!-- Module Filter Pills -->
            <div class="audit-module-pills" id="audit-module-pills">
                <button type="button" class="audit-pill ${this.selectedModule === 'ALL' ? CLASS_ACTIVE : ''}" data-module="ALL">
                    ${I18n.t('ALL_MODULES')}
                </button>
                <button type="button" class="audit-pill ${this.selectedModule === 'ACCOUNTING' ? CLASS_ACTIVE : ''}" data-module="ACCOUNTING">
                    <span class="module-dot module-dot-accounting"></span> ${I18n.t('MODULE_ACCOUNTING')}
                </button>
                <button type="button" class="audit-pill ${this.selectedModule === 'BANKING' ? CLASS_ACTIVE : ''}" data-module="BANKING">
                    <span class="module-dot module-dot-banking"></span> ${I18n.t('MODULE_BANKING')}
                </button>
                <button type="button" class="audit-pill ${this.selectedModule === 'FILES' ? CLASS_ACTIVE : ''}" data-module="FILES">
                    <span class="module-dot module-dot-files"></span> ${I18n.t('MODULE_FILES')}
                </button>
                <button type="button" class="audit-pill ${this.selectedModule === 'COMPANY' ? CLASS_ACTIVE : ''}" data-module="COMPANY">
                    <span class="module-dot module-dot-company"></span> ${I18n.t('MODULE_COMPANY')}
                </button>
                <button type="button" class="audit-pill ${this.selectedModule === 'USERS' ? CLASS_ACTIVE : ''}" data-module="USERS">
                    <span class="module-dot module-dot-users"></span> ${I18n.t('MODULE_USERS')}
                </button>
            </div>

            <div id="audit-stream-container" class="audit-stream-container">
                <div class="inbox-loading-state">
                    <div class="spinner"></div>
                    <p>${I18n.t('INITIALIZING')}</p>
                </div>
            </div>
        `;

        this.bindControls();
        await this.loadAuditLogs();
    }

    private bindControls(): void {
        if (!this.panelElement) return;

        const refreshBtn = this.panelElement.querySelector('#audit-refresh-btn') as HTMLButtonElement | null;
        if (refreshBtn) {
            refreshBtn.onclick = () => this.loadAuditLogs();
        }

        const downloadBtn = this.panelElement.querySelector('#audit-download-btn') as HTMLButtonElement | null;
        if (downloadBtn) {
            downloadBtn.onclick = () => this.downloadCurrentAuditLog();
        }

        const modeSlider = this.panelElement.querySelector('#audit-mode-slider') as HTMLInputElement | null;
        if (modeSlider) {
            modeSlider.onchange = () => {
                this.isTechnicalMode = modeSlider.checked;
                this.updateModeLabels();
                this.renderEntries();
            };
        }

        const funcLabel = this.panelElement.querySelector('#mode-functional-label') as HTMLElement | null;
        if (funcLabel) {
            funcLabel.onclick = () => {
                if (this.isTechnicalMode && modeSlider) {
                    modeSlider.checked = false;
                    this.isTechnicalMode = false;
                    this.updateModeLabels();
                    this.renderEntries();
                }
            };
        }

        const techLabel = this.panelElement.querySelector('#mode-technical-label') as HTMLElement | null;
        if (techLabel) {
            techLabel.onclick = () => {
                if (!this.isTechnicalMode && modeSlider) {
                    modeSlider.checked = true;
                    this.isTechnicalMode = true;
                    this.updateModeLabels();
                    this.renderEntries();
                }
            };
        }

        const searchInput = this.panelElement.querySelector('#audit-search-input') as HTMLInputElement | null;
        if (searchInput) {
            searchInput.oninput = () => {
                this.searchQuery = searchInput.value.trim().toLowerCase();
                this.renderEntries();
            };
        }

        const pillsContainer = this.panelElement.querySelector('#audit-module-pills');
        if (pillsContainer) {
            pillsContainer.querySelectorAll('.audit-pill').forEach(pill => {
                pill.addEventListener(HTTP_EVENT_CLICK, () => {
                    const mod = pill.getAttribute('data-module') || 'ALL';
                    this.selectedModule = mod;
                    pillsContainer.querySelectorAll('.audit-pill').forEach(p => p.classList.remove(CLASS_ACTIVE));
                    pill.classList.add(CLASS_ACTIVE);
                    this.renderEntries();
                });
            });
        }
    }

    private updateModeLabels(): void {
        const funcLabel = this.panelElement?.querySelector('#mode-functional-label');
        const techLabel = this.panelElement?.querySelector('#mode-technical-label');
        if (funcLabel && techLabel) {
            funcLabel.classList.toggle(CLASS_ACTIVE, !this.isTechnicalMode);
            techLabel.classList.toggle(CLASS_ACTIVE, this.isTechnicalMode);
        }
    }

    private async loadAuditLogs(): Promise<void> {
        const streamContainer = this.panelElement?.querySelector('#audit-stream-container') as HTMLElement | null;
        if (!streamContainer) return;

        streamContainer.innerHTML = `
            <div class="inbox-loading-state">
                <div class="spinner"></div>
                <p>${I18n.t('INITIALIZING')}</p>
            </div>
        `;

        try {
            this.auditEntries = await this.companyManager.getAuditLogs(300);
            this.populateYearDropdown();
            this.renderEntries();
        } catch (err: any) {
            console.error("Failed to load audit logs:", err);
            const msg = this.escapeHtml(err?.message || I18n.t('FAILED_TO_CONNECT'));
            streamContainer.innerHTML = `
                <div class="status-error">
                    <p>${msg}</p>
                </div>
            `;
        }
    }

    private populateYearDropdown(): void {
        const yearSelect = this.panelElement?.querySelector('#audit-year-select') as HTMLSelectElement | null;
        if (!yearSelect) return;

        const yearsSet = new Set<number>();
        for (const entry of this.auditEntries) {
            if (entry.timestamp_unix_ms) {
                const yr = new Date(entry.timestamp_unix_ms).getFullYear();
                if (yr > 0) yearsSet.add(yr);
            }
        }
        // Also ensure current year is selectable
        yearsSet.add(new Date().getFullYear());

        const sortedYears = Array.from(yearsSet).sort((a, b) => b - a);
        const previousSelectedValue = yearSelect.value;

        yearSelect.innerHTML = '';

        const allOption = document.createElement('option');
        allOption.value = '0';
        allOption.textContent = I18n.t('ALL_YEARS');
        yearSelect.appendChild(allOption);

        for (const yr of sortedYears) {
            const option = document.createElement('option');
            option.value = yr.toString();
            option.textContent = yr.toString();
            yearSelect.appendChild(option);
        }

        if (previousSelectedValue && (previousSelectedValue === '0' || sortedYears.includes(Number.parseInt(previousSelectedValue)))) {
            yearSelect.value = previousSelectedValue;
            this.selectedYear = Number.parseInt(previousSelectedValue);
        } else {
            yearSelect.value = this.selectedYear.toString();
        }

        yearSelect.onchange = () => {
            this.selectedYear = Number.parseInt(yearSelect.value);
            this.renderEntries();
        };
    }

    private getFilteredEntries(): AuditEntry[] {
        return this.auditEntries.filter(entry => {
            // 1. Year filter
            if (this.selectedYear > 0 && entry.timestamp_unix_ms) {
                const entryYear = new Date(entry.timestamp_unix_ms).getFullYear();
                if (entryYear !== this.selectedYear) return false;
            }

            // 2. Module filter
            if (this.selectedModule !== 'ALL' && entry.module !== this.selectedModule) {
                return false;
            }

            // 3. Search query filter
            if (this.searchQuery) {
                const query = this.searchQuery;
                const matchSummary = entry.human_summary?.toLowerCase().includes(query);
                const matchAction = entry.action?.toLowerCase().includes(query) || this.getActionLabel(entry.action).toLowerCase().includes(query);
                const matchModule = entry.module?.toLowerCase().includes(query) || this.getModuleLabel(entry.module).toLowerCase().includes(query);
                const matchUser = (entry.user_name?.toLowerCase().includes(query)) || (entry.user_email?.toLowerCase().includes(query));
                const matchIP = entry.ip_address?.toLowerCase().includes(query);
                const matchDetails = entry.technical_details
                    ? Object.entries(entry.technical_details).some(([k, v]) => k.toLowerCase().includes(query) || v.toLowerCase().includes(query))
                    : false;

                if (!matchSummary && !matchAction && !matchModule && !matchUser && !matchIP && !matchDetails) {
                    return false;
                }
            }

            return true;
        });
    }

    private renderEntries(): void {
        const streamContainer = this.panelElement?.querySelector('#audit-stream-container') as HTMLElement | null;
        if (!streamContainer) return;

        const filtered = this.getFilteredEntries();

        if (filtered.length === 0) {
            streamContainer.innerHTML = `
                <div class="inbox-empty-state">
                    <span class="inbox-empty-icon">📜</span>
                    <h3>${I18n.t('AUDIT_NO_EVENTS')}</h3>
                    <p class="text-muted">Inga händelser matchar dina valda filter.</p>
                </div>
            `;
            return;
        }

        if (this.isTechnicalMode) {
            streamContainer.innerHTML = this.renderTechnicalView(filtered);
        } else {
            streamContainer.innerHTML = this.renderFunctionalView(filtered);
        }

        this.bindEntryActions(streamContainer);
    }

    private renderFunctionalView(entries: AuditEntry[]): string {
        return `
            <div class="audit-timeline">
                ${entries.map(entry => {
                    const userDisplay = entry.user_name || entry.user_email || entry.user_id || 'System';
                    const moduleClass = this.getModuleBadgeClass(entry.module);
                    const moduleLabel = this.getModuleLabel(entry.module);
                    const actionLabel = this.getActionLabel(entry.action);
                    const formattedTime = entry.timestamp_formatted || (entry.timestamp_unix_ms ? new Date(entry.timestamp_unix_ms).toLocaleString('sv-SE') : '-');

                    return `
                        <div class="audit-card audit-functional-card" data-entry-id="${entry.id}">
                            <div class="audit-card-top">
                                <div class="audit-card-meta">
                                    <span class="audit-badge ${moduleClass}">${this.escapeHtml(moduleLabel)}</span>
                                    <span class="audit-action-tag">${this.escapeHtml(actionLabel)}</span>
                                    <span class="audit-timestamp">${formattedTime}</span>
                                </div>
                                <div class="audit-user-badge" title="Användare: ${this.escapeHtml(userDisplay)}">
                                    <span class="audit-user-icon">👤</span>
                                    <span class="audit-user-name">${this.escapeHtml(userDisplay)}</span>
                                </div>
                            </div>
                            <div class="audit-card-body">
                                <p class="audit-summary-text">${this.formatHumanSummary(entry.human_summary)}</p>
                            </div>
                        </div>
                    `;
                }).join('')}
            </div>
        `;
    }

    private renderTechnicalView(entries: AuditEntry[]): string {
        const fullJsonString = JSON.stringify(entries, null, 2);
        const escapedJson = this.escapeHtml(fullJsonString);

        return `
            <div class="audit-technical-container">
                <div class="audit-full-json-card">
                    <pre class="audit-full-json-pre"><code class="font-mono">${escapedJson}</code></pre>
                </div>
            </div>
        `;
    }

    private bindEntryActions(_container: HTMLElement): void {
        // No custom per-entry button actions needed currently
    }

    private getModuleLabel(module: string): string {
        const key = `MODULE_${module}`;
        const translated = I18n.t(key);
        if (translated && translated !== key) {
            return translated;
        }
        switch (module) {
            case 'ACCOUNTING': return 'Bokföring';
            case 'BANKING': return 'Bank';
            case 'FILES': return 'Filer';
            case 'USERS': return 'Användare';
            case 'COMPANY': return 'Företag';
            default: return module;
        }
    }

    private getActionLabel(action: string): string {
        const key = `AUDIT_ACTION_${action}`;
        const translated = I18n.t(key);
        if (translated && translated !== key) {
            return translated;
        }
        switch (action) {
            // Accounting
            case 'INITIAL_BALANCE_SET': return 'Ingående balans';
            case 'TRANSACTION_CREATE': return 'Skapa verifikation';
            case 'TRANSACTION_UPDATE': return 'Ändra verifikation';
            case 'TRANSACTION_DELETE': return 'Ta bort verifikation';
            case 'ACCOUNT_SET': return 'Hantera konto';
            case 'ACCOUNT_DELETE': return 'Ta bort konto';
            case 'SETTINGS_UPDATE': return 'Inställningar';
            // Banking
            case 'BANK_ACCOUNT_CREATE': return 'Skapa bankkonto';
            case 'BANK_ACCOUNT_UPDATE': return 'Ändra bankkonto';
            case 'BANK_ACCOUNT_DELETE': return 'Ta bort bankkonto';
            case 'BANK_TRANSACTIONS_IMPORT': return 'Importera transaktioner';
            case 'BANK_TRANSACTION_DELETE': return 'Ta bort transaktion';
            case 'BANK_RECONCILE': return 'Avstämning';
            case 'BANK_UNRECONCILE': return 'Ångra avstämning';
            case 'BANK_RECONCILE_MIGRATE': return 'Flytta koppling';
            case 'BANK_RECONCILE_UNLINK': return 'Koppla från';
            // Files
            case 'FILE_UPLOAD': return 'Ladda upp fil';
            case 'FILE_REFERENCE_UPDATE': return 'Koppla fil';
            case 'FILE_DELETE': return 'Ta bort fil';
            // Company & Users
            case 'COMPANY_CREATE': return 'Skapa företag';
            case 'COMPANY_IMPORT': return 'Importera företag';
            case 'COMPANY_UPDATE': return 'Uppdatera företag';
            case 'COMPANY_DELETE': return 'Ta bort företag';
            case 'USER_ROLE_SET': return 'Ändra användarbehörighet';
            default: return action;
        }
    }

    private getModuleBadgeClass(module: string): string {
        switch (module) {
            case 'ACCOUNTING':
                return 'badge-accounting';
            case 'BANKING':
                return 'badge-banking';
            case 'FILES':
                return 'badge-files';
            case 'USERS':
                return 'badge-users';
            case 'COMPANY':
                return 'badge-company';
            default:
                return 'badge-default';
        }
    }

    private formatHumanSummary(summary: string): string {
        if (!summary) return '-';
        // Highlight transaction numbers e.g. #20260001
        return this.escapeHtml(summary).replace(/#(\d+)/g, '<strong class="tx-highlight">#$1</strong>');
    }

    public downloadCurrentAuditLog(): void {
        const filtered = this.getFilteredEntries();
        const compId = this.companyManager.getCompanyId() || 'company';
        const yearStr = this.selectedYear > 0 ? String(this.selectedYear) : 'all';

        const now = new Date();
        const pad = (n: number) => String(n).padStart(2, '0');
        const ts = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}_${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;

        if (this.isTechnicalMode) {
            const jsonStr = JSON.stringify(filtered, null, 2);
            this.triggerBrowserDownload(`audit_log_${compId}_${yearStr}_${ts}.json`, jsonStr, 'application/json;charset=utf-8');
        } else {
            const txtStr = this.formatFunctionalTextLog(filtered, compId, yearStr);
            this.triggerBrowserDownload(`revisionslogg_${compId}_${yearStr}_${ts}.txt`, txtStr, 'text/plain;charset=utf-8');
        }
    }

    public formatFunctionalTextLog(entries: AuditEntry[], compId: string, yearStr: string): string {
        const companyName = this.companyManager.getCompanyDetails?.()?.name || compId;
        const nowStr = new Date().toLocaleString('sv-SE');
        const periodStr = this.selectedYear > 0 ? String(this.selectedYear) : (I18n.t('ALL_YEARS') || 'Alla år');

        const lines: string[] = [
            '='.repeat(80),
            `REVISIONSLOGG - ${companyName} (${compId})`,
            `Period: ${periodStr} | Exporterad: ${nowStr} | Totalt antal händelser: ${entries.length}`,
            '='.repeat(80),
            ''
        ];

        for (const entry of entries) {
            const timestamp = entry.timestamp_formatted || (entry.timestamp_unix_ms ? new Date(entry.timestamp_unix_ms).toLocaleString('sv-SE') : '-');
            const user = entry.user_name ? `${entry.user_name} (${entry.user_email || entry.user_id})` : (entry.user_email || entry.user_id || 'System');
            const moduleLabel = this.getModuleLabel(entry.module);
            const actionLabel = this.getActionLabel(entry.action);
            lines.push(`[${timestamp}] [${moduleLabel}: ${actionLabel}]`);
            lines.push(`Användare: ${user}`);
            lines.push(`Händelse:  ${entry.human_summary || '-'}`);
            lines.push('-'.repeat(80));
        }

        return lines.join('\n');
    }

    private triggerBrowserDownload(filename: string, content: string, mimeType: string): void {
        const blob = new Blob([content], { type: mimeType });
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = filename;
        document.body.appendChild(a);
        a.click();
        a.remove();
        URL.revokeObjectURL(url);
    }

    private escapeHtml(text?: string): string {
        if (!text) return '';
        const div = document.createElement('div');
        div.textContent = text;
        return div.innerHTML;
    }
}
