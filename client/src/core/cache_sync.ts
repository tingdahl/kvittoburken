import {
    CacheSyncService,
    type CacheInvalidationMetadata as GenericCacheInvalidationMetadata,
    type CacheInvalidationPayload as GenericCacheInvalidationPayload,
    type InvalidationListener as GenericInvalidationListener,
} from '@tingdahl/tsutils/cache';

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

export type CacheInvalidationMetadata = GenericCacheInvalidationMetadata<CacheEntityType>;
export type CacheInvalidationPayload = GenericCacheInvalidationPayload<CacheDomain, CacheEntityType>;
export type InvalidationListener = GenericInvalidationListener<CacheDomain, CacheEntityType>;

export { CacheSyncService };

export const CacheSync = new CacheSyncService<CacheDomain, CacheEntityType>({
    channelName: CACHE_CHANNEL_NAME,
});
