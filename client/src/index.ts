import { UserManager, User } from "oidc-client-ts";
import { I18n } from "./i18n.js";
import { MenuManager } from "./menu.js";
import { PanelHandler, PageManager } from "./pagemanager.js";
import { HeaderHandler } from "./header.js";
import { SignInPanelHandler } from "./auth.js";
import { CompanyManager } from "./company.js";
const signInPanelId: string = 'sign-in-panel';
const selectCompanyPanelId: string = 'select-company-panel';
const companySettingsPanelId: string = 'company-settings-panel';

//Global variables
let userManager: UserManager | null = null;
const companyManager = new CompanyManager(
    async () => {
        if (!userManager) return null;
        const user = await userManager.getUser();
        return user?.id_token || null;
    },
    (companyId) => {
        // When a company is loaded, enable the side menus!
        menuManager.disableMenus(false);
    }
);

// Setup initial load 
document.addEventListener("DOMContentLoaded", init);

const headerHandler = new HeaderHandler(() => userManager);
const pageManager = new PageManager('main-content');
const menuManager = new MenuManager();

function showError(msg?: string): void {
    document.getElementById('loading-state')!.style.display = 'none';
    const el = document.getElementById('error-state')!
    if (msg) {
        const p = el.querySelector('p');
        if (p) p.textContent = msg;
    }
    el.style.display = 'block';
}

async function init(): Promise<void> {

    menuManager.init();
    menuManager.setMenuItemClickedCallback((pageId: string) => {
        pageManager.showPanel(pageId);
    });
    
    pageManager.onPanelShown = (pageId: string) => {
        menuManager.setSelectedItem(pageId);
    };

    try {
        await I18n.load('sv'); // Default to Swedish as requested
        await headerHandler.init();
        await pageManager.init();

        // Default to disabled menus until authenticated and company selected
        menuManager.disableMenus(true);

        // Check for existing session
        if (!userManager) {
            throw new Error("User manager not initialized");
        }

        // Process OIDC redirect callback if URL has code and state
        if (window.location.search.includes("code=") && window.location.search.includes("state=")) {
            try {
                await userManager.signinCallback();
                // Clean up the URL
                window.history.replaceState({}, document.title, window.location.pathname);
            } catch (err) {
                console.error("Error processing OIDC callback:", err);
            }
        }

        const user = await userManager.getUser();
        if (user && !user.expired) {
            try {
                const companiesList = await companyManager.getCompanies(true);

                if (companiesList.length === 1) {
                    // Exactly one company found, auto-select it and redirect!
                    menuManager.disableMenus(false);
                    pageManager.showPanel('company-summary-panel');
                    return;
                }
            } catch (e) {
                console.error("Error auto-fetching companies for redirect:", e);
            }

            // Already logged in, multiple or zero companies — show selection
            pageManager.showPanel(selectCompanyPanelId);
            return;
        }

        // Not authenticated — show login button
        pageManager.showPanel(signInPanelId);


    } catch (e) {
        console.error("Initialization failed:", e);
        showError();
    }
}


pageManager.addPanel(new SignInPanelHandler(
    (um: UserManager) => { userManager = um; },
    showError
));

pageManager.addPanel(companyManager.selectionPage);
