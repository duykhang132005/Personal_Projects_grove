// Build-time settings for sign-in and sync. Both come from VITE_* env vars
// (see .env.example). When either is missing, sign-in is hidden and Grove
// works only in this browser, exactly like the plain GitHub Pages build.

function clean(value: unknown): string {
  return typeof value === 'string' ? value.trim() : '';
}

/** Base URL of the Grove API, without a trailing slash */
export const API_URL = clean(import.meta.env.VITE_API_URL).replace(/\/+$/, '');

/** Google OAuth web client id */
export const GOOGLE_CLIENT_ID = clean(import.meta.env.VITE_GOOGLE_CLIENT_ID);

/** True when both settings are present, so accounts and sync can be offered */
export const SYNC_ENABLED = API_URL !== '' && GOOGLE_CLIENT_ID !== '';
