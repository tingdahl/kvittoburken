import { CompanyManager } from "../features/company/company_manager.js";
import { PanelHandler, PageManager } from "@tingdahl/tsutils/ui";
import { AuthManager, roleToString, Role } from "./auth.js";
import { HTTP_EVENT_CLICK } from "./common.js";
import { setupThemeToggle } from "./theme_manager.js";
import { getCapabilities } from "./capabilities.js";

export class HeaderHandler extends PanelHandler {
    private readonly companyNameKey = 'company-name';
    private readonly companySettingsKey = 'company-settings';
    private readonly roleKey = 'current-role';
    private readonly userKey = 'user';
    private readonly themeToggleBtnKey = 'theme-toggle-btn';

    private companyManager: CompanyManager;
    private authManager: AuthManager;
    private pageManager: PageManager;
    private themeToggleCleanup: (() => void) | null = null;

    constructor(authManager: AuthManager, companyManager: CompanyManager, pageManager: PageManager) {
        super('main-header');
        this.authManager = authManager;
        this.companyManager = companyManager;
        this.pageManager = pageManager;
    }

    async init(): Promise<void> {
        await super.init();

        const companySettingsEl = document.getElementById(this.companySettingsKey);
        if (companySettingsEl) {
            companySettingsEl.addEventListener(HTTP_EVENT_CLICK, (e) => {
                e.preventDefault();
                this.pageManager.showPanel(this.companyManager.settingsPanelId);
            });
        }

        if (this.themeToggleCleanup) {
            this.themeToggleCleanup();
            this.themeToggleCleanup = null;
        }
        const themeBtn = document.getElementById(this.themeToggleBtnKey);
        if (themeBtn) {
            this.themeToggleCleanup = setupThemeToggle(themeBtn);
        }
    }

    async refresh(): Promise<void> {
        await super.refresh();

        const companyNameEl = document.getElementById(this.companyNameKey);
        const companySettingsEl = document.getElementById(this.companySettingsKey);
        const roleEl = document.getElementById(this.roleKey);
        const userEl = document.getElementById(this.userKey);

        const user = await this.authManager.getUser();
        const caps = getCapabilities();

        if (!caps.auth_required) {
            if (userEl?.parentElement) {
                userEl.parentElement.style.display = 'none';
            }
            if (roleEl?.parentElement) {
                roleEl.parentElement.style.display = 'none';
            }

            const company = this.companyManager.getCompanyDetails();
            const companyId = this.companyManager.getCompanyId();
            if (company && companyId) {
                companyNameEl!.innerText = company.name || '';
                companySettingsEl!.style.display = 'inline';
            } else {
                companyNameEl!.innerText = '';
                companySettingsEl!.style.display = 'none';
            }
            return;
        }

        if (userEl?.parentElement) {
            userEl.parentElement.style.display = '';
        }
        if (roleEl?.parentElement) {
            roleEl.parentElement.style.display = '';
        }

        if (user) {
            userEl!.style.display = 'block';
            userEl!.innerText = user.name || user.email || '';

            const company = this.companyManager.getCompanyDetails();
            const companyId = this.companyManager.getCompanyId();

            if (company && companyId) {
                companyNameEl!.innerText = company.name || '';
                companySettingsEl!.style.display = 'inline';
                const role = this.authManager.getRole(companyId);
                if (role !== null && role !== undefined) {
                    roleEl!.style.display = 'block';
                    roleEl!.innerText = roleToString(role);
                } else {
                    roleEl!.style.display = 'none';
                }
            } else {
                companyNameEl!.innerText = '';
                companySettingsEl!.style.display = 'none';
                roleEl!.style.display = 'none';
            }
        } else {
            userEl!.style.display = 'none';
        }
    }
}
