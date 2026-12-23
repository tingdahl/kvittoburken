import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { appExtension } from '@app-extension';
import { AccountingSettingsPage } from './accounting_settings_page.js';
import { I18n } from '../../core/i18n.js';

describe('AccountingSettingsPage read-only mode', () => {
    let mockAccountingManager: any;
    let page: AccountingSettingsPage;

    beforeEach(() => {
        document.body.className = '';
        I18n.setTranslations({
            ERROR_SUBSCRIPTION_REQUIRED: 'Aktiv prenumeration krävs för att göra ändringar.',
            ALL_YEARS: 'Alla år',
        });

        document.body.innerHTML = `
            <div id="accounting-settings-panel">
                <input type="date" id="locked-until-date-input" data-write-action>
                <input type="radio" id="accounting-method-accrual" name="accounting-method" value="accrual" checked data-write-action>
                <input type="radio" id="accounting-method-cash" name="accounting-method" value="cash" data-write-action>
                <button type="button" id="clear-locked-until-button" data-write-action>Rensa</button>
                <button type="button" id="save-accounting-settings-button" data-write-action>Spara</button>
                <p id="accounting-settings-status"></p>
                <select id="accounting-settings-sie-year-select"></select>
                <button type="button" id="export-sie-button">Exportera SIE</button>
                <button type="button" id="import-sie-button" data-write-action>Importera SIE</button>
            </div>
        `;

        mockAccountingManager = {
            getSettings: vi.fn().mockResolvedValue({ lockedUntilDateId: 0, cashBasisAccounting: false }),
            getTransactions: vi.fn().mockResolvedValue([{ dateId: 20260501 }]),
            saveSettings: vi.fn().mockResolvedValue(undefined),
            companyManager: {
                getCompanyId: vi.fn().mockReturnValue('123'),
            },
        };

        page = new AccountingSettingsPage(mockAccountingManager);
    });

    afterEach(() => {
        vi.restoreAllMocks();
        document.body.className = '';
    });

    it('disables settings mutations and SIE import while keeping SIE export enabled', async () => {
        vi.spyOn(appExtension, 'isReadOnly').mockReturnValue(true);

        await page.init();
        await page.refresh();

        expect((document.getElementById('locked-until-date-input') as HTMLInputElement).disabled).toBe(true);
        expect((document.getElementById('accounting-method-accrual') as HTMLInputElement).disabled).toBe(true);
        expect((document.getElementById('accounting-method-cash') as HTMLInputElement).disabled).toBe(true);
        expect((document.getElementById('clear-locked-until-button') as HTMLButtonElement).disabled).toBe(true);
        expect((document.getElementById('save-accounting-settings-button') as HTMLButtonElement).disabled).toBe(true);
        expect((document.getElementById('import-sie-button') as HTMLButtonElement).disabled).toBe(true);

        expect((document.getElementById('accounting-settings-sie-year-select') as HTMLSelectElement).disabled).toBe(false);
        expect((document.getElementById('export-sie-button') as HTMLButtonElement).disabled).toBe(false);

        await page.saveSettingsClicked();
        expect(mockAccountingManager.saveSettings).not.toHaveBeenCalled();
    });
});
