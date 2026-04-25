export class MenuManager {
    private containers!: NodeListOf<HTMLElement>;
    private categories!: NodeListOf<HTMLElement>;
    private menuItems!: NodeListOf<HTMLAnchorElement>;
    private isDisabled: boolean = false;

    constructor() {}

    public init(): void {
        console.log("MenuManager initialized");
        this.categories = document.querySelectorAll('.sidebar-category');
        this.containers = document.querySelectorAll('.sidebar-item-container');
        this.menuItems = document.querySelectorAll('.sidebar-item a[page]');

        this.collapseAll();

        this.categories.forEach(category => {
            category.addEventListener('click', (event) => this.handleCategoryClick(event, category));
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

    public onMenuItemPressed(callback: (pageId: string) => void): void {
        this.menuItems.forEach(item => {
            item.addEventListener('click', (event) => {
                event.preventDefault();
                
                if (this.isDisabled) return;
                
                const pageId = item.getAttribute('page');
                if (pageId) {
                    callback(pageId);
                }
            });
        });
    }
}
