import { UserManager, User } from "oidc-client-ts";
import { I18n } from "./i18n.js";
import { MenuManager } from "./menu.js";
import { PageManager } from "./pagemanager.js";
import { HeaderHandler } from "./header.js";
import { AuthManager, SignInPanelHandler } from "./auth.js";
import { CompanyManager } from "./company.js";
import { setupProtoLogging } from "./proto_logger.js";

// Initialize protobuf debug logging
setupProtoLogging();

const signInPanelId: string = 'sign-in-panel';

//Global variables
var companyManager = new CompanyManager(getToken, companySelectionChanged);

// Setup initial load 
document.addEventListener("DOMContentLoaded", init);

const authManager = new AuthManager(showError);
const pageManager = new PageManager('main-content');
const menuManager = new MenuManager();
const headerHandler = new HeaderHandler(authManager, companyManager, pageManager);


const signInPanelHandler = new SignInPanelHandler();
pageManager.addPanel(signInPanelHandler);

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
    await authManager.init();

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

        // Establish session (handles OIDC callback + existing sessions + fetches /api/v1/users/me)
        const isAuthenticated = await authManager.establishSession();

        if (isAuthenticated) {
            try {
                const companiesList = await companyManager.getCompanies(true);

                if (companiesList.length > 1) {
                    menuManager.disableMenus(true);
                    pageManager.showPanel(companyManager.selectCompanyPanelId);
                    return;
                }
            } catch (e) {
                console.error("Error auto-fetching companies for redirect:", e);
            }
        }
        else {
            // Not authenticated — show login button
            pageManager.showPanel(signInPanelId);
        }

    } catch (e) {
        console.error("Initialization failed:", e);
        showError();
    }
}

function companySelectionChanged(companyId: string): void {
    const companyDetails = companyManager.getCompanyDetails();
    if (!companyDetails) {
        pageManager.showPanel(companyManager.selectCompanyPanelId);
        return;
    }

    menuManager.disableMenus(false);
    pageManager.showPanel(companyManager.companySummaryPanelId);
    headerHandler.refresh();
}


async function getToken(): Promise<string | null> {
    return await authManager.getIdToken();
}




pageManager.addPanel(companyManager.selectionPage);
pageManager.addPanel(companyManager.settingsPage);
pageManager.addPanel(companyManager.chartOfAccountsPage);
pageManager.addPanel(companyManager.transactionsPage);
