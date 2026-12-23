import { I18n } from "../../../core/i18n.js";
import { CLASS_SELECTED, CLASS_HIGHLIGHTED } from "../../../core/common.js";

export interface AccountItem {
    number: number;
    name: string;
    description?: string;
}

export class AccountCombobox {
    private container: HTMLElement;
    private accounts: AccountItem[];
    private selectedNumber: number | null;
    private onSelect: (accountNumber: number | null) => void;

    private inputEl: HTMLInputElement | null = null;
    private dropdownEl: HTMLElement | null = null;
    private optionsListEl: HTMLElement | null = null;

    private filteredAccounts: AccountItem[] = [];
    private highlightedIndex: number = -1;
    private isOpen: boolean = false;

    private documentClickListener: ((e: PointerEvent) => void) | null = null;

    constructor(
        container: HTMLElement,
        accounts: AccountItem[],
        initialAccountNumber: number | null,
        onSelect: (accountNumber: number | null) => void
    ) {
        this.container = container;
        this.accounts = accounts;
        this.selectedNumber = initialAccountNumber;
        this.onSelect = onSelect;
        this.filteredAccounts = [...accounts];

        this.render();
    }

    public setValue(accountNumber: number | null): void {
        this.selectedNumber = accountNumber;
        this.updateInputDisplay();
    }

    public destroy(): void {
        if (this.documentClickListener) {
            document.removeEventListener('pointerdown', this.documentClickListener);
            this.documentClickListener = null;
        }
        this.container.innerHTML = '';
    }

    private render(): void {
        this.container.innerHTML = `
            <div class="account-combobox">
                <div class="combobox-input-wrapper">
                    <input type="text"
                           class="form-input combobox-input"
                           placeholder="${I18n.t('SEARCH_ACCOUNT_PLACEHOLDER')}"
                           autocomplete="off"
                           spellcheck="false"
                           data-write-action />
                    <span class="combobox-arrow">▼</span>
                </div>
                <div class="combobox-dropdown hidden">
                    <ul class="combobox-options-list"></ul>
                </div>
            </div>
        `;

        this.inputEl = this.container.querySelector('.combobox-input');
        this.dropdownEl = this.container.querySelector('.combobox-dropdown');
        this.optionsListEl = this.container.querySelector('.combobox-options-list');

        this.updateInputDisplay();
        this.attachEvents();
    }

    private updateInputDisplay(): void {
        if (!this.inputEl) return;
        if (this.selectedNumber !== null) {
            const acc = this.accounts.find(a => a.number === this.selectedNumber);
            if (acc) {
                this.inputEl.value = `${acc.number} - ${acc.name}`;
                return;
            }
        }
        this.inputEl.value = '';
    }

    private attachEvents(): void {
        if (!this.inputEl) return;

        this.inputEl.addEventListener('focus', () => {
            this.inputEl?.select();
            this.filterOptions(this.inputEl?.value || '');
            this.openDropdown();
        });

        this.inputEl.addEventListener('input', () => {
            this.filterOptions(this.inputEl?.value || '');
            if (!this.isOpen) {
                this.openDropdown();
            }
        });

        this.inputEl.addEventListener('keydown', (e: KeyboardEvent) => {
            this.handleKeyDown(e);
        });

        this.documentClickListener = (e: PointerEvent) => {
            if (!this.container.contains(e.target as Node)) {
                this.closeDropdown();
                this.resolveBlurSelection();
            }
        };
        document.addEventListener('pointerdown', this.documentClickListener);
    }

    private filterOptions(query: string): void {
        const q = query.trim().toLowerCase();

        // If query matches current selected account label exactly, show full list
        const currentAcc = this.accounts.find(a => a.number === this.selectedNumber);
        const currentLabel = currentAcc ? `${currentAcc.number} - ${currentAcc.name}`.toLowerCase() : '';

        if (!q || q === currentLabel) {
            this.filteredAccounts = [...this.accounts];
        } else {
            this.filteredAccounts = this.accounts.filter(a => {
                const numStr = a.number.toString();
                const nameStr = (a.name || '').toLowerCase();
                const descStr = (a.description || '').toLowerCase();
                return numStr.includes(q) || nameStr.includes(q) || descStr.includes(q);
            });
        }

        // Highlight first item or currently selected item
        if (this.selectedNumber !== null) {
            const idx = this.filteredAccounts.findIndex(a => a.number === this.selectedNumber);
            this.highlightedIndex = idx >= 0 ? idx : (this.filteredAccounts.length > 0 ? 0 : -1);
        } else {
            this.highlightedIndex = this.filteredAccounts.length > 0 ? 0 : -1;
        }

        this.renderOptionsList();
    }

    private renderOptionsList(): void {
        if (!this.optionsListEl) return;

        this.optionsListEl.innerHTML = '';

        if (this.filteredAccounts.length === 0) {
            const noRes = document.createElement('li');
            noRes.className = 'combobox-no-results';
            noRes.textContent = I18n.t('NO_MATCHING_ACCOUNTS');
            this.optionsListEl.appendChild(noRes);
            return;
        }

        this.filteredAccounts.forEach((acc, index) => {
            const li = document.createElement('li');
            li.className = 'combobox-option';
            if (index === this.highlightedIndex) {
                li.classList.add(CLASS_HIGHLIGHTED);
            }
            if (acc.number === this.selectedNumber) {
                li.classList.add(CLASS_SELECTED);
            }

            li.innerHTML = `
                <div class="option-header">
                    <span class="option-number">${acc.number}</span>
                    <span class="option-name">${acc.name}</span>
                </div>
                ${acc.description ? `<div class="option-desc">${acc.description}</div>` : ''}
            `;

            li.addEventListener('mouseenter', () => {
                this.setHighlightedIndex(index, false);
            });

            li.addEventListener('pointerdown', (e) => {
                e.preventDefault(); // Prevent input blur
                this.selectAccount(acc);
            });

            this.optionsListEl!.appendChild(li);
        });

        this.scrollToHighlighted();
    }

    private setHighlightedIndex(index: number, scroll: boolean = true): void {
        if (index < 0 || index >= this.filteredAccounts.length) return;
        this.highlightedIndex = index;

        const items = this.optionsListEl?.querySelectorAll('.combobox-option');
        if (items) {
            items.forEach((item, i) => {
                if (i === index) {
                    item.classList.add(CLASS_HIGHLIGHTED);
                } else {
                    item.classList.remove(CLASS_HIGHLIGHTED);
                }
            });
        }

        if (scroll) {
            this.scrollToHighlighted();
        }
    }

    private scrollToHighlighted(): void {
        if (!this.optionsListEl || this.highlightedIndex < 0) return;
        const items = this.optionsListEl.querySelectorAll('.combobox-option');
        const highlightedEl = items[this.highlightedIndex] as HTMLElement;
        if (highlightedEl && this.dropdownEl) {
            const dropdownTop = this.dropdownEl.scrollTop;
            const dropdownHeight = this.dropdownEl.clientHeight;
            const elTop = highlightedEl.offsetTop;
            const elHeight = highlightedEl.offsetHeight;

            if (elTop < dropdownTop) {
                this.dropdownEl.scrollTop = elTop;
            } else if (elTop + elHeight > dropdownTop + dropdownHeight) {
                this.dropdownEl.scrollTop = elTop + elHeight - dropdownHeight;
            }
        }
    }

    private handleKeyDown(e: KeyboardEvent): void {
        if (!this.isOpen && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
            this.openDropdown();
            e.preventDefault();
            return;
        }

        switch (e.key) {
            case 'ArrowDown':
                e.preventDefault();
                if (this.highlightedIndex < this.filteredAccounts.length - 1) {
                    this.setHighlightedIndex(this.highlightedIndex + 1);
                }
                break;

            case 'ArrowUp':
                e.preventDefault();
                if (this.highlightedIndex > 0) {
                    this.setHighlightedIndex(this.highlightedIndex - 1);
                }
                break;

            case 'Enter':
                e.preventDefault();
                if (this.isOpen && this.highlightedIndex >= 0 && this.highlightedIndex < this.filteredAccounts.length) {
                    this.selectAccount(this.filteredAccounts[this.highlightedIndex]);
                }
                break;

            case 'Tab':
                if (this.isOpen) {
                    if (this.highlightedIndex >= 0 && this.highlightedIndex < this.filteredAccounts.length) {
                        this.selectAccount(this.filteredAccounts[this.highlightedIndex]);
                    } else {
                        this.closeDropdown();
                        this.resolveBlurSelection();
                    }
                }
                break;

            case 'Escape':
                e.preventDefault();
                this.closeDropdown();
                this.updateInputDisplay();
                break;
        }
    }

    private selectAccount(acc: AccountItem): void {
        this.selectedNumber = acc.number;
        this.updateInputDisplay();
        this.closeDropdown();
        this.onSelect(acc.number);
    }

    private resolveBlurSelection(): void {
        if (!this.inputEl) return;
        const text = this.inputEl.value.trim();

        if (!text) {
            this.selectedNumber = null;
            this.onSelect(null);
            return;
        }

        // Try exact number match (e.g. user typed "1930")
        const num = parseInt(text, 10);
        if (!isNaN(num)) {
            const accByNum = this.accounts.find(a => a.number === num);
            if (accByNum) {
                this.selectAccount(accByNum);
                return;
            }
        }

        // If only 1 filtered match, select it
        if (this.filteredAccounts.length === 1) {
            this.selectAccount(this.filteredAccounts[0]);
            return;
        }

        // Otherwise revert back to previously selected
        this.updateInputDisplay();
    }

    private openDropdown(): void {
        if (this.dropdownEl) {
            this.dropdownEl.style.display = 'block';
            this.isOpen = true;
            this.renderOptionsList();
        }
    }

    private closeDropdown(): void {
        if (this.dropdownEl) {
            this.dropdownEl.style.display = 'none';
            this.isOpen = false;
        }
    }
}
