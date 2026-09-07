import {
    HTTP_EVENT_CLICK,
    CLASS_SELECTED,
    CLASS_HIDDEN,
    CLASS_OPEN,
    ID_MOBILE_MENU_TOGGLE,
    ID_MOBILE_MENU_CLOSE,
    ID_SIDEBAR_BACKDROP,
    ID_SIDEBAR_CONTAINER,
} from "./common.js";

export type MenuItemClickedCallback = (itemId: string) => void;

export class MenuManager {
    private containers!: NodeListOf<HTMLElement>;
    private categories!: NodeListOf<HTMLElement>;
    private menuItems!: NodeListOf<HTMLAnchorElement>;
    private mobileMenuToggle: HTMLButtonElement | null = null;
    private mobileMenuClose: HTMLButtonElement | null = null;
    private sidebarBackdrop: HTMLElement | null = null;
    private sidebarContainer: HTMLElement | null = null;
    private isDisabled: boolean = false;
    private isMobileMenuOpen: boolean = false;
    private menuItemClickedCallback?: MenuItemClickedCallback;

    constructor() { }

    public init(): void {
        this.categories = document.querySelectorAll('.sidebar-category');
        this.containers = document.querySelectorAll('.sidebar-item-container');
        this.menuItems = document.querySelectorAll('.sidebar-item a[page]');

        this.mobileMenuToggle = document.getElementById(ID_MOBILE_MENU_TOGGLE) as HTMLButtonElement | null;
        this.mobileMenuClose = document.getElementById(ID_MOBILE_MENU_CLOSE) as HTMLButtonElement | null;
        this.sidebarBackdrop = document.getElementById(ID_SIDEBAR_BACKDROP);
        this.sidebarContainer = document.getElementById(ID_SIDEBAR_CONTAINER);

        this.collapseAll();

        this.categories.forEach(category => {
            category.addEventListener(HTTP_EVENT_CLICK, (event) => this.handleCategoryClick(event, category));
        });

        this.menuItems.forEach(item => {
            item.addEventListener(HTTP_EVENT_CLICK, (event) => this.handleItemClick(event, item));
        });

        this.initMobileNavigation();
    }

    private initMobileNavigation(): void {
        if (this.mobileMenuToggle) {
            this.mobileMenuToggle.addEventListener(HTTP_EVENT_CLICK, (e) => {
                e.preventDefault();
                this.toggleMobileMenu();
            });
        }

        if (this.mobileMenuClose) {
            this.mobileMenuClose.addEventListener(HTTP_EVENT_CLICK, (e) => {
                e.preventDefault();
                this.closeMobileMenu();
            });
        }

        if (this.sidebarBackdrop) {
            this.sidebarBackdrop.addEventListener(HTTP_EVENT_CLICK, (e) => {
                e.preventDefault();
                this.closeMobileMenu();
            });
        }

        document.addEventListener('keydown', (e: KeyboardEvent) => {
            if (e.key === 'Escape' && this.isMobileMenuOpen) {
                this.closeMobileMenu();
            }
        });

        window.addEventListener('resize', () => {
            if (window.innerWidth >= 768 && this.isMobileMenuOpen) {
                this.closeMobileMenu();
            }
        });
    }

    public openMobileMenu(): void {
        this.isMobileMenuOpen = true;
        if (this.sidebarContainer) {
            this.sidebarContainer.classList.add(CLASS_OPEN);
        }
        if (this.sidebarBackdrop) {
            this.sidebarBackdrop.classList.remove(CLASS_HIDDEN);
            this.sidebarBackdrop.classList.add(CLASS_OPEN);
        }
        if (this.mobileMenuToggle) {
            this.mobileMenuToggle.setAttribute('aria-expanded', 'true');
        }
    }

    public closeMobileMenu(): void {
        this.isMobileMenuOpen = false;
        if (this.sidebarContainer) {
            this.sidebarContainer.classList.remove(CLASS_OPEN);
        }
        if (this.sidebarBackdrop) {
            this.sidebarBackdrop.classList.remove(CLASS_OPEN);
            this.sidebarBackdrop.classList.add(CLASS_HIDDEN);
        }
        if (this.mobileMenuToggle) {
            this.mobileMenuToggle.setAttribute('aria-expanded', 'false');
        }
    }

    public toggleMobileMenu(): void {
        if (this.isMobileMenuOpen) {
            this.closeMobileMenu();
        } else {
            this.openMobileMenu();
        }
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
            this.closeMobileMenu();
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

        // Auto-close mobile drawer upon navigation
        if (window.innerWidth < 768) {
            this.closeMobileMenu();
        }
    }

}
