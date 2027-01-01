/**
 * Common HTTP methods, headers, and media types used across the application.
 */

export const HTTP_METHOD_GET = 'GET' as const;
export const HTTP_METHOD_POST = 'POST' as const;
export const HTTP_METHOD_PUT = 'PUT' as const;
export const HTTP_METHOD_DELETE = 'DELETE' as const;

export const HEADER_CONTENT_TYPE = 'Content-Type' as const;
export const HEADER_AUTHORIZATION = 'Authorization' as const;
export const BEARER_PREFIX = 'Bearer ' as const;

export const CONTENT_TYPE_PROTOBUF = 'application/x-protobuf' as const;
export const CONTENT_TYPE_JSON = 'application/json' as const;
export const CONTENT_TYPE_OCTET_STREAM = 'application/octet-stream' as const;
export const CONTENT_TYPE_ZIP = 'application/zip' as const;

export const HTTP_STATUS_OK = 200 as const;
export const HTTP_STATUS_CREATED = 201 as const;
export const HTTP_STATUS_BAD_REQUEST = 400 as const;
export const HTTP_STATUS_UNAUTHORIZED = 401 as const;
export const HTTP_STATUS_FORBIDDEN = 403 as const;
export const HTTP_STATUS_NOT_FOUND = 404 as const;
export const HTTP_STATUS_PAYLOAD_TOO_LARGE = 413 as const;
export const HTTP_STATUS_UNPROCESSABLE_ENTITY = 422 as const;
export const HTTP_STATUS_INTERNAL_SERVER_ERROR = 500 as const;

export const ERROR_NO_COMPANY_SELECTED = 'No company selected' as const;

export const HTTP_EVENT_CLICK = 'click' as const;

export const CLASS_HIDDEN = 'hidden' as const;
export const CLASS_ACTIVE = 'active' as const;
export const CLASS_SELECTED = 'selected' as const;
export const CLASS_DRAGOVER = 'dragover' as const;
export const CLASS_EXPANDED = 'expanded' as const;
export const CLASS_HIGHLIGHTED = 'highlighted' as const;
export const CLASS_OPEN = 'open' as const;

export const ID_MOBILE_MENU_TOGGLE = 'mobile-menu-toggle' as const;
export const ID_MOBILE_MENU_CLOSE = 'mobile-menu-close' as const;
export const ID_SIDEBAR_BACKDROP = 'sidebar-backdrop' as const;
export const ID_SIDEBAR_CONTAINER = 'sidebar-container' as const;

export const STORAGE_THEME_PREFERENCE = 'kvittoburken_theme' as const;


declare const __ASSETS_BASE_URL__: string | undefined;
declare const __API_BASE_URL__: string | undefined;

export const ASSETS_BASE_URL: string = typeof __ASSETS_BASE_URL__ !== 'undefined' ? __ASSETS_BASE_URL__ : '';
export const API_BASE_URL: string = typeof __API_BASE_URL__ !== 'undefined' ? __API_BASE_URL__ : '';

export const API_BASE_PATH = `${API_BASE_URL}/api/v1`;
export const API_COMPANIES_PATH = `${API_BASE_URL}/api/v1/companies`;
export const AUTH_CONFIG_PATH = `${ASSETS_BASE_URL}/auth-config.json`;
export const API_USERS_ME_PATH = `${API_BASE_URL}/api/v1/users/me`;
export const API_AUTH_TOKEN_PATH = `${API_BASE_URL}/api/v1/auth/token`;
export const API_CAPABILITIES_PATH = `${API_BASE_URL}/api/v1/capabilities`;
export const API_CLIENT_LOGS_PATH = `${API_BASE_URL}/api/v1/client-logs`;

export function getCompanyApiPath(companyId: string | number | any, subpath?: string): string {
    const compIdStr = String(companyId);
    return subpath ? `${API_COMPANIES_PATH}/${compIdStr}/${subpath}` : `${API_COMPANIES_PATH}/${compIdStr}`;
}

export function getAuthBearerString(token: string): string {
    return `${BEARER_PREFIX}${token}`;
}

