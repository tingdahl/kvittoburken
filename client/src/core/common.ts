/**
 * Common HTTP methods, headers, and media types used across the application.
 */

export const HTTP_METHOD_GET = 'GET' as const;
export const HTTP_METHOD_POST = 'POST' as const;
export const HTTP_METHOD_PUT = 'PUT' as const;
export const HTTP_METHOD_DELETE = 'DELETE' as const;

export const HEADER_CONTENT_TYPE = 'Content-Type' as const;
export const HEADER_AUTHORIZATION = 'Authorization' as const;

export const CONTENT_TYPE_PROTOBUF = 'application/x-protobuf' as const;
export const CONTENT_TYPE_JSON = 'application/json' as const;
export const CONTENT_TYPE_OCTET_STREAM = 'application/octet-stream' as const;

export const HTTP_STATUS_UNPROCESSABLE_ENTITY = 422 as const;

export const HTTP_EVENT_CLICK = 'click' as const;


declare const __ASSETS_BASE_URL__: string | undefined;

export const ASSETS_BASE_URL: string = typeof __ASSETS_BASE_URL__ !== 'undefined' ? __ASSETS_BASE_URL__ : '';
export const API_BASE_PATH = '/api/v1' as const;
export const API_COMPANIES_PATH = '/api/v1/companies' as const;
export const API_CONFIG_PATH = '/api/v1/config' as const;
export const API_USERS_ME_PATH = '/api/v1/users/me' as const;
export const API_AUTH_TOKEN_PATH = '/api/v1/auth/token' as const;

export function getCompanyApiPath(companyId: string | number | any, subpath?: string): string {
    const compIdStr = String(companyId);
    return subpath ? `${API_COMPANIES_PATH}/${compIdStr}/${subpath}` : `${API_COMPANIES_PATH}/${compIdStr}`;
}

export function getAuthBearerString(token: string): string {
    return `Bearer ${token}`;
}
