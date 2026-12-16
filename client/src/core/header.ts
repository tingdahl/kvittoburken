import { CompanyManager } from "../features/company/company_manager.js";
import { PanelHandler, PageManager } from "@tingdahl/tsutils/ui";
import { AuthManager, roleToString, Role } from "./auth.js";
import { HTTP_EVENT_CLICK } from "./common.js";
import { setupThemeToggle } from "./theme_manager.js";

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

        if (user) {
            if (userEl?.parentElement) {
                userEl.parentElement.style.display = '';
            }
            userEl!.style.display = '';
            userEl!.innerText = user.name || user.email || '';

            const company = this.companyManager.getCompanyDetails();
            const companyId = this.companyManager.getCompanyId();

            if (company && companyId) {
                companyNameEl!.innerText = company.name || '';
                companySettingsEl!.style.display = 'inline';
                const role = this.authManager.getRole(companyId);
                if (role !== null && role !== undefined) {
                    if (roleEl?.parentElement) {
                        roleEl.parentElement.style.display = '';
                    }
                    roleEl!.style.display = '';
                    roleEl!.innerText = roleToString(role);
                } else {
                    if (roleEl?.parentElement) {
                        roleEl.parentElement.style.display = 'none';
                    }
                    roleEl!.innerText = '';
                }
            } else {
                companyNameEl!.innerText = '';
                companySettingsEl!.style.display = 'none';
                if (roleEl?.parentElement) {
                    roleEl.parentElement.style.display = 'none';
                }
                roleEl!.innerText = '';
            }
        } else {
            if (userEl?.parentElement) {
                userEl.parentElement.style.display = 'none';
            }
            userEl!.innerText = '';
            if (roleEl?.parentElement) {
                roleEl.parentElement.style.display = 'none';
            }
            roleEl!.innerText = '';
            companyNameEl!.innerText = '';
            companySettingsEl!.style.display = 'none';
        }
    }
}
