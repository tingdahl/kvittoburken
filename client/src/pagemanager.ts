export class PanelHandler {
    id: string;

    async refresh(): Promise<void> {
    }

    constructor(id: string) {
        this.id = id;
    }

    async init(): Promise<void> {
        return Promise.resolve();
    }
}

export class PageManager {
    parentElementId: string;
    panels: PanelHandler[];
    public onPanelShown?: (id: string) => void;

    constructor(parentElementId: string) {
        this.parentElementId = parentElementId;
        this.panels = [];
    }

    async init(): Promise<void[]> {
        const initPromise = this.panels.map(item => item.init())
        return Promise.all(initPromise);
    }

    addPanel(panel: PanelHandler): void {
        this.panels.push(panel);
    }

    showPanel(id: string): void {
        this.panels.forEach((panel) => {
            if (panel.id === id) {
                panel.refresh();
            }
        });

        const parentElement = document.getElementById(this.parentElementId);
        if (parentElement) {
            for (const child of parentElement.children) {
                const htmlChild: HTMLElement = child as HTMLElement;
                if (htmlChild.id === id) {
                    htmlChild.style.display = 'block';
                } else {
                    htmlChild.style.display = 'none';
                }
            }
        } else {
            console.error(`PageManager: Could not find parent element with ID ${this.parentElementId}`);
        }

        if (this.onPanelShown) {
            this.onPanelShown(id);
        }
    }
}
