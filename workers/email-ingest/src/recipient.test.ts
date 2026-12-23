import { describe, it, expect } from 'vitest';
import { parseRecipientTenantId } from './recipient.js';

describe('parseRecipientTenantId', () => {
    const domain = 'email.kvittoburken.se';

    it('accepts valid numeric tenant IDs', () => {
        expect(parseRecipientTenantId('123456@email.kvittoburken.se', domain)).toBe('123456');
        expect(parseRecipientTenantId('1@email.kvittoburken.se', domain)).toBe('1');
        expect(parseRecipientTenantId('9007199254740991@email.kvittoburken.se', domain)).toBe('9007199254740991');
    });

    it('handles uppercase domain, whitespace, and angle-bracket display format', () => {
        expect(parseRecipientTenantId('  42@EMAIL.KVITTOBURKEN.SE  ', domain)).toBe('42');
        expect(parseRecipientTenantId('Kvittoburken <987654@email.kvittoburken.se>', domain)).toBe('987654');
    });

    it('rejects non-numeric, zero, leading-zero, tagged, wrong-domain, and overflowing IDs', () => {
        expect(parseRecipientTenantId('0@email.kvittoburken.se', domain)).toBeNull();
        expect(parseRecipientTenantId('00123@email.kvittoburken.se', domain)).toBeNull();
        expect(parseRecipientTenantId('abc@email.kvittoburken.se', domain)).toBeNull();
        expect(parseRecipientTenantId('123+tag@email.kvittoburken.se', domain)).toBeNull();
        expect(parseRecipientTenantId('123.45@email.kvittoburken.se', domain)).toBeNull();
        expect(parseRecipientTenantId('-123@email.kvittoburken.se', domain)).toBeNull();
        expect(parseRecipientTenantId('123@other.kvittoburken.se', domain)).toBeNull();
        expect(parseRecipientTenantId('123@kvittoburken.se', domain)).toBeNull();
        expect(parseRecipientTenantId('9007199254740992@email.kvittoburken.se', domain)).toBeNull();
        expect(parseRecipientTenantId('not-an-email', domain)).toBeNull();
        expect(parseRecipientTenantId('', domain)).toBeNull();
    });
});
