import { API_CAPABILITIES_PATH } from './common.js';

export interface AppCapabilities {
    mode: 'server' | 'local';
    multi_user: boolean;
    auth_required: boolean;
    incoming_email_domain?: string;
    skattekonto_enabled: boolean;
}

const DEFAULT_CAPABILITIES: AppCapabilities = {
    mode: 'server',
    multi_user: true,
    auth_required: true,
    skattekonto_enabled: false,
};

let currentCapabilities: AppCapabilities = { ...DEFAULT_CAPABILITIES };

/**
 * Loads runtime capabilities from /api/v1/capabilities.
 * Falls back to multi-user server defaults if the request fails or returns invalid JSON.
 */
export async function loadCapabilities(): Promise<AppCapabilities> {
    try {
        const resp = await fetch(API_CAPABILITIES_PATH, { cache: 'no-store' });
        if (resp.ok) {
            const raw = await resp.json();
            if (raw && typeof raw === 'object') {
                const nextCaps: AppCapabilities = {
                    mode: raw.mode === 'local' ? 'local' : 'server',
                    multi_user: typeof raw.multi_user === 'boolean' ? raw.multi_user : DEFAULT_CAPABILITIES.multi_user,
                    auth_required: typeof raw.auth_required === 'boolean' ? raw.auth_required : DEFAULT_CAPABILITIES.auth_required,
                    skattekonto_enabled: typeof raw.skattekonto_enabled === 'boolean' ? raw.skattekonto_enabled : DEFAULT_CAPABILITIES.skattekonto_enabled,
                };
                if (typeof raw.incoming_email_domain === 'string' && raw.incoming_email_domain.trim() !== '') {
                    nextCaps.incoming_email_domain = raw.incoming_email_domain.trim();
                }
                currentCapabilities = nextCaps;
                return currentCapabilities;
            }
        }
    } catch {
        // Fall back to server defaults when capabilities endpoint is unavailable
    }
    currentCapabilities = { ...DEFAULT_CAPABILITIES };
    return currentCapabilities;
}

/**
 * Returns the currently cached runtime capabilities.
 */
export function getCapabilities(): AppCapabilities {
    return currentCapabilities;
}

/**
 * Overrides capabilities in unit tests. Pass null to restore defaults.
 */
export function setCapabilitiesForTest(caps: Partial<AppCapabilities> | null): void {
    currentCapabilities = caps
        ? { ...DEFAULT_CAPABILITIES, ...caps }
        : { ...DEFAULT_CAPABILITIES };
}
