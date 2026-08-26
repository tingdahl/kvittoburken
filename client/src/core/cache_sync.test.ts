import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { CacheSync, CacheInvalidationPayload, CACHE_DOMAIN_BANKING } from "./cache_sync.js";

describe("CacheSync", () => {
    it("notifies listeners when a valid invalidation payload is received", () => {
        const listener = vi.fn();
        const unsubscribe = CacheSync.onInvalidate(listener);

        // Simulate incoming message from another tab
        const payload: CacheInvalidationPayload = {
            domain: CACHE_DOMAIN_BANKING,
            companyId: "123",
            senderTabId: "other-tab-456",
            timestamp: Date.now(),
        };

        // Trigger listener directly through broadcast or test
        (CacheSync as any).notifyListeners(payload);

        expect(listener).toHaveBeenCalledWith(payload);

        unsubscribe();
        listener.mockClear();

        (CacheSync as any).notifyListeners(payload);
        expect(listener).not.toHaveBeenCalled();
    });

    it("has a unique tab ID", () => {
        expect(CacheSync.getTabId()).toBeTruthy();
        expect(typeof CacheSync.getTabId()).toBe("string");
    });
});
