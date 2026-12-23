const TENANT_ID_PATTERN = /^[1-9][0-9]*$/;
const MAX_SAFE_TENANT_ID = BigInt(Number.MAX_SAFE_INTEGER);

/**
 * Extracts and validates the numeric tenant ID from an email recipient address.
 * Returns the canonical decimal tenant ID string if and only if the address matches
 * `<tenant_id>@<expectedDomain>` with a positive integer within Number.MAX_SAFE_INTEGER.
 */
export function parseRecipientTenantId(toAddress: string, expectedDomain: string): string | null {
    if (!toAddress || !expectedDomain) {
        return null;
    }

    let addr = toAddress.trim();
    const angleMatch = addr.match(/<([^<>]+)>/);
    if (angleMatch) {
        addr = angleMatch[1].trim();
    }

    const parts = addr.split('@');
    if (parts.length !== 2) {
        return null;
    }

    const localPart = parts[0].trim();
    const domainPart = parts[1].trim().toLowerCase();
    const normalizedExpected = expectedDomain.trim().toLowerCase();

    if (!domainPart || domainPart !== normalizedExpected) {
        return null;
    }

    if (!TENANT_ID_PATTERN.test(localPart)) {
        return null;
    }

    if (BigInt(localPart) > MAX_SAFE_TENANT_ID) {
        return null;
    }

    return localPart;
}
