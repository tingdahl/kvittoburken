export class PanelHandler {
    id: string;
    el: HTMLElement | null;

    async refresh(): Promise<void> {
    }

    constructor(id: string) {
        this.id = id;
        this.el = document.getElementById(id);
    }

    async init(): Promise<void> {
        return Promise.resolve();
    }
}

export class PageManager {
    parentElement: HTMLElement | null;
    panels: PanelHandler[];

    constructor(parentElementId: string) {
        this.parentElement = document.getElementById(parentElementId);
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

        if (this.parentElement) {
            for (const child of this.parentElement.children) {
                const htmlChild: HTMLElement = child as HTMLElement;
                if (htmlChild.id === id) {
                    htmlChild.style.display = 'block';
                } else {
                    htmlChild.style.display = 'none';
                }
            }
        }
    }
}
