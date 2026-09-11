import { User } from "oidc-client-ts";
import { CompanyManager } from "../features/company/company_manager.js";
import { PanelHandler, PageManager } from "@tingdahl/tsutils/ui";
import { AuthManager, roleToString, Role } from "./auth.js";
import { HTTP_EVENT_CLICK } from "./common.js";

export class HeaderHandler extends PanelHandler {
    private readonly companyNameKey = 'company-name';
    private readonly companySettingsKey = 'company-settings';
    private readonly legalIdKey = 'legal-id';
    private readonly roleKey = 'current-role';
    private readonly userKey = 'user';

    private companyManager: CompanyManager;
    private authManager: AuthManager;
    private pageManager: PageManager;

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
    }

    async refresh(): Promise<void> {
        await super.refresh();

        const companyNameEl = document.getElementById(this.companyNameKey);
        const companySettingsEl = document.getElementById(this.companySettingsKey);
        const legalIdEl = document.getElementById(this.legalIdKey);
        const roleEl = document.getElementById(this.roleKey);
        const userEl = document.getElementById(this.userKey);

        const user: User | null = await this.authManager.getUser();

        if (user && !user.expired) {
            userEl!.style.display = 'block';
            userEl!.innerText = user.profile.name || '';

            const company = this.companyManager.getCompanyDetails();
            const companyId = this.companyManager.getCompanyId();

            if (company && companyId) {
                companyNameEl!.innerText = company.name || '';
                companySettingsEl!.style.display = 'inline';
                legalIdEl!.style.display = 'block';
                legalIdEl!.innerText = company.legalId || '';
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
                legalIdEl!.style.display = 'none';
                roleEl!.style.display = 'none';
            }
        } else {
            userEl!.style.display = 'none';
        }
    }
}
