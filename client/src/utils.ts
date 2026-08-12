/**
 * Helper function to perform a two-step fetch:
 * 1. Request a JSON payload from the API that contains a signed URL (`url` field).
 * 2. Fetch the actual file data from that signed URL (without forwarding headers like Authorization).
 * 
 * @param apiUrl The API endpoint that returns the signed URL JSON
 * @param init Optional RequestInit options (e.g. headers) for the first API call
 * @returns A promise that resolves to the downloaded file's ArrayBuffer
 */
export async function fetchSignedUrlData(apiUrl: string, init?: RequestInit): Promise<ArrayBuffer> {
    const response = await fetch(apiUrl, init);
    if (!response.ok) {
        throw new Error(`Failed to fetch signed URL from API: ${response.statusText}`);
    }
    
    const { url } = await response.json();
    if (!url) {
        throw new Error("API response did not contain a valid signed URL");
    }

    const fileResponse = await fetch(url);
    if (!fileResponse.ok) {
        throw new Error(`Failed to download file from signed URL: ${fileResponse.statusText}`);
    }

    return await fileResponse.arrayBuffer();
}
