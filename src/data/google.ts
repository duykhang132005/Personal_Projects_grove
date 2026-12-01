import { GOOGLE_CLIENT_ID } from './config';
import { decodeIdToken, type IdTokenClaims } from './session';

// Google Identity Services (GIS): loads Google's script on demand, renders
// the official button, and keeps the current ID token for API calls.

interface GoogleIdApi {
  initialize(config: {
    client_id: string;
    callback: (response: { credential?: string }) => void;
    auto_select?: boolean;
    cancel_on_tap_outside?: boolean;
    use_fedcm_for_prompt?: boolean;
  }): void;
  renderButton(parent: HTMLElement, options: Record<string, string | number>): void;
  prompt(): void;
  disableAutoSelect(): void;
}

declare global {
  interface Window {
    google?: { accounts: { id: GoogleIdApi } };
  }
}

const SCRIPT_URL = 'https://accounts.google.com/gsi/client';
/** The token lasts for this tab only, so a reload does not need a new sign-in */
const TOKEN_KEY = 'grove-id-token';
/** Treat a token as expired a minute early */
const EXPIRY_SLACK_S = 60;

export interface SignedInToken extends IdTokenClaims {
  jwt: string;
}

let loading: Promise<GoogleIdApi> | null = null;
let current: SignedInToken | null = readStoredToken();
const listeners = new Set<(token: SignedInToken) => void>();

function readStoredToken(): SignedInToken | null {
  try {
    const jwt = sessionStorage.getItem(TOKEN_KEY);
    const claims = jwt ? decodeIdToken(jwt) : null;
    return jwt && claims ? { ...claims, jwt } : null;
  } catch {
    return null;
  }
}

function handleCredential(response: { credential?: string }): void {
  const jwt = response.credential;
  const claims = jwt ? decodeIdToken(jwt) : null;
  if (!jwt || !claims) return;
  current = { ...claims, jwt };
  try {
    sessionStorage.setItem(TOKEN_KEY, jwt);
  } catch {
    // Kept in memory only
  }
  for (const listener of listeners) listener(current);
}

/** Loads and initializes GIS once; rejects when the script cannot load (offline, blocked) */
export function loadGoogle(): Promise<GoogleIdApi> {
  if (loading) return loading;
  loading = new Promise<GoogleIdApi>((resolve, reject) => {
    const ready = () => {
      const api = window.google?.accounts?.id;
      if (!api) {
        reject(new Error('Google sign-in did not load'));
        return;
      }
      api.initialize({
        client_id: GOOGLE_CLIENT_ID,
        callback: handleCredential,
        auto_select: true,
        cancel_on_tap_outside: true,
        use_fedcm_for_prompt: true,
      });
      resolve(api);
    };
    if (window.google?.accounts?.id) {
      ready();
      return;
    }
    const script = document.createElement('script');
    script.src = SCRIPT_URL;
    script.async = true;
    script.onload = ready;
    script.onerror = () => reject(new Error('Google sign-in did not load'));
    document.head.appendChild(script);
  });
  // Allow a retry after a failed load
  loading.catch(() => {
    loading = null;
  });
  return loading;
}

/** Calls listener for every new sign-in; returns an unsubscribe function */
export function onSignIn(listener: (token: SignedInToken) => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** The current ID token for this account, or null when it is missing or expired */
export function validToken(sub: string): string | null {
  if (!current || current.sub !== sub) return null;
  if (current.exp - EXPIRY_SLACK_S <= Date.now() / 1000) return null;
  return current.jwt;
}

/** Asks Google for a fresh token without a click when the user already agreed */
export function requestSilentToken(): void {
  loadGoogle()
    .then((api) => api.prompt())
    .catch(() => {
      // The sidebar shows "Sign in again" instead
    });
}

export function renderGoogleButton(parent: HTMLElement, width = 240): Promise<void> {
  return loadGoogle().then((api) => {
    parent.replaceChildren();
    api.renderButton(parent, {
      type: 'standard',
      theme: 'outline',
      size: 'large',
      text: 'signin_with',
      shape: 'pill',
      width,
    });
  });
}

/** Forgets the token and stops automatic sign-in on this browser */
export function signOutOfGoogle(): void {
  current = null;
  try {
    sessionStorage.removeItem(TOKEN_KEY);
  } catch {
    // Nothing stored
  }
  window.google?.accounts?.id?.disableAutoSelect();
}
