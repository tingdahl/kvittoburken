import { HTTP_EVENT_CLICK, CLASS_SELECTED } from "./common.js";

export type MenuItemClickedCallback = (itemId: string) => void;

export class MenuManager {
    private containers!: NodeListOf<HTMLElement>;
    private categories!: NodeListOf<HTMLElement>;
    private menuItems!: NodeListOf<HTMLAnchorElement>;
    private isDisabled: boolean = false;
    private menuItemClickedCallback?: MenuItemClickedCallback;

    constructor() { }

    public init(): void {
        this.categories = document.querySelectorAll('.sidebar-category');
        this.containers = document.querySelectorAll('.sidebar-item-container');
        this.menuItems = document.querySelectorAll('.sidebar-item a[page]');

        this.collapseAll();

        this.categories.forEach(category => {
            category.addEventListener(HTTP_EVENT_CLICK, (event) => this.handleCategoryClick(event, category));
        });

        this.menuItems.forEach(item => {
            item.addEventListener(HTTP_EVENT_CLICK, (event) => this.handleItemClick(event, item));
        });
    }

    public setMenuItemClickedCallback(callback: MenuItemClickedCallback): void {
        this.menuItemClickedCallback = callback;
    }

    public setSelectedItem(pageId: string): void {
        this.menuItems.forEach(item => {
            if (item.getAttribute('page') === pageId) {
                item.classList.add(CLASS_SELECTED);

                // Ensure the parent category is expanded
                const container = item.closest('.sidebar-item-container') as HTMLElement;
                if (container && container.style.display !== 'block') {
                    this.collapseAll();
                    container.style.display = 'block';
                }
            } else {
                item.classList.remove(CLASS_SELECTED);
            }
        });
    }

    public disableMenus(disabled: boolean): void {
        this.isDisabled = disabled;

        const sidebar = document.querySelector('.sidebar');
        if (sidebar) {
            if (disabled) {
                sidebar.classList.add('menu-disabled');
            } else {
                sidebar.classList.remove('menu-disabled');
            }
        }

        if (disabled) {
            this.collapseAll();
        }
    }

    private collapseAll(): void {
        this.containers.forEach(container => {
            container.style.display = 'none';
        });
    }

    private handleCategoryClick(event: Event, category: HTMLElement): void {
        event.preventDefault();

        if (this.isDisabled) return;

        const childElement = category.querySelector('.sidebar-item-container') as HTMLElement;

        // Prevent toggling if the click was inside the sub-menu itself
        if (childElement && childElement.contains(event.target as Node)) {
            return;
        }

        if (childElement) {
            const isExpanded = childElement.style.display === 'block';
            this.collapseAll();
            if (!isExpanded) {
                childElement.style.display = 'block';
            }
        }
    }

    private handleItemClick(event: Event, item: HTMLAnchorElement): void {
        event.preventDefault();

        if (this.isDisabled) return;

        const pageId = item.getAttribute('page');
        if (pageId && this.menuItemClickedCallback) {
            this.menuItemClickedCallback(pageId);
        }
    }

}
