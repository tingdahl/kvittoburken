export const CACHE_CHANNEL_NAME = 'kvittoburken_cache_sync';

export const CACHE_DOMAIN_ACCOUNTING = 'accounting' as const;
export const CACHE_DOMAIN_BANKING = 'banking' as const;
export const CACHE_DOMAIN_FILES = 'files' as const;
export const CACHE_DOMAIN_COMPANIES = 'companies' as const;
export const CACHE_DOMAIN_USERS = 'users' as const;
export const CACHE_DOMAIN_ALL = 'all' as const;

export type CacheDomain =
    | typeof CACHE_DOMAIN_ACCOUNTING
    | typeof CACHE_DOMAIN_BANKING
    | typeof CACHE_DOMAIN_FILES
    | typeof CACHE_DOMAIN_COMPANIES
    | typeof CACHE_DOMAIN_USERS
    | typeof CACHE_DOMAIN_ALL;

export const CACHE_ENTITY_TRANSACTION = 'transaction' as const;
export const CACHE_ENTITY_ACCOUNT = 'account' as const;
export const CACHE_ENTITY_FILE = 'file' as const;
export const CACHE_ENTITY_BANK_TRANSACTION = 'bank_transaction' as const;
export const CACHE_ENTITY_ALL = 'all' as const;

export type CacheEntityType =
    | typeof CACHE_ENTITY_TRANSACTION
    | typeof CACHE_ENTITY_ACCOUNT
    | typeof CACHE_ENTITY_FILE
    | typeof CACHE_ENTITY_BANK_TRANSACTION
    | typeof CACHE_ENTITY_ALL;

export interface CacheInvalidationMetadata {
    entityType?: CacheEntityType | string;
    entityId?: number | string;
}

export interface CacheInvalidationPayload {
    domain: CacheDomain;
    companyId?: string;
    entityType?: CacheEntityType | string;
    entityId?: number | string;
    senderTabId: string;
    timestamp: number;
}

export type InvalidationListener = (payload: CacheInvalidationPayload) => void;

class CacheSyncService {
    private channel: BroadcastChannel | null = null;
    private tabId: string;
    private listeners: Set<InvalidationListener> = new Set();

    constructor() {
        this.tabId = Math.random().toString(36).substring(2) + Date.now().toString(36);
        if (typeof BroadcastChannel !== 'undefined') {
            try {
                this.channel = new BroadcastChannel(CACHE_CHANNEL_NAME);
                this.channel.onmessage = (event: MessageEvent<CacheInvalidationPayload>) => {
                    if (event.data && event.data.senderTabId !== this.tabId) {
                        this.notifyListeners(event.data);
                    }
                };
            } catch (e) {
                console.warn('BroadcastChannel not supported or failed to initialize:', e);
            }
        }
    }

    public broadcastInvalidation(
        domain: CacheDomain,
        companyId?: string | number | any,
        metadata?: CacheInvalidationMetadata
    ): void {
        const payload: CacheInvalidationPayload = {
            domain,
            companyId: companyId != null ? String(companyId) : undefined,
            entityType: metadata?.entityType,
            entityId: metadata?.entityId,
            senderTabId: this.tabId,
            timestamp: Date.now(),
        };

        if (this.channel) {
            try {
                this.channel.postMessage(payload);
            } catch (e) {
                console.warn('Failed to broadcast cache invalidation:', e);
            }
        }
        this.notifyListeners(payload);
    }

    public onInvalidate(listener: InvalidationListener): () => void {
        this.listeners.add(listener);
        return () => this.listeners.delete(listener);
    }

    private notifyListeners(payload: CacheInvalidationPayload): void {
        this.listeners.forEach(listener => {
            try {
                listener(payload);
            } catch (e) {
                console.error('Error in cache invalidation listener:', e);
            }
        });
    }

    public getTabId(): string {
        return this.tabId;
    }

    public close(): void {
        if (this.channel) {
            this.channel.close();
            this.channel = null;
        }
        this.listeners.clear();
    }
}

export const CacheSync = new CacheSyncService();
