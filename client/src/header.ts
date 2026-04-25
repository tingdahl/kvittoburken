import { User, UserManager } from "oidc-client-ts";
import { PanelHandler } from "./pagemanager.js";

export class HeaderHandler extends PanelHandler {
    private companyNameKey: string = "company-name";
    private companySettingsKey: string = "company-settings";
    private legalIdKey: string = "legal-id";
    private roleKey: string = "current-role";
    private userKey: string = "user";

    private companyNameEl: HTMLElement | null = null;
    private companySettingsEl: HTMLElement | null = null;
    private legalIdEl: HTMLElement | null = null;
    private roleEl: HTMLElement | null = null;
    private userEl: HTMLElement | null = null;

    private getUserManager: () => UserManager | null;

    constructor(getUserManager: () => UserManager | null) {
        super('main-header');
        this.getUserManager = getUserManager;
        this.companyNameEl = document.getElementById(this.companyNameKey);
        this.companySettingsEl = document.getElementById(this.companySettingsKey);
        this.legalIdEl = document.getElementById(this.legalIdKey);
        this.roleEl = document.getElementById(this.roleKey);
        this.userEl = document.getElementById(this.userKey);
    }

    async refresh(): Promise<void> {
        await super.refresh();

        const um = this.getUserManager();
        if (!um) return;

        const user: User | null = await um.getUser();

        if (user && !user.expired) {
            this.userEl!.style.display = 'block';
            this.userEl!.innerText = user.profile.name || '';
        } else {
            this.userEl!.style.display = 'none';
        }
    }
}
