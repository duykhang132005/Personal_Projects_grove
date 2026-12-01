import { LEGACY_STORAGE_KEY } from './storage';

/** Sample data that never leaves this browser */
export const DEMO_STORAGE_KEY = 'grove-demo-data-v1';
/** Which mode the user picked on the welcome screen */
export const MODE_KEY = 'grove-mode-v1';

export interface Account {
  /** Google account id (the ID token "sub") */
  sub: string;
  email: string;
  name?: string;
}

export type Mode = { kind: 'demo' } | ({ kind: 'account' } & Account);

/** Local copy of a signed-in account's data */
export function accountStorageKey(sub: string): string {
  return `grove-account-${sub}`;
}

export function storageKeyFor(mode: Mode): string {
  return mode.kind === 'account' ? accountStorageKey(mode.sub) : DEMO_STORAGE_KEY;
}

function isAccount(value: unknown): value is Account {
  const v = value as Account | null;
  return Boolean(v) && typeof v!.sub === 'string' && v!.sub !== '' && typeof v!.email === 'string';
}

export function readMode(): Mode | null {
  try {
    const raw = localStorage.getItem(MODE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Mode;
    if (parsed.kind === 'demo') return { kind: 'demo' };
    if (parsed.kind === 'account' && isAccount(parsed)) {
      return { kind: 'account', sub: parsed.sub, email: parsed.email, name: parsed.name };
    }
  } catch {
    // Unreadable choice: ask again
  }
  return null;
}

export function writeMode(mode: Mode | null): void {
  try {
    if (mode) localStorage.setItem(MODE_KEY, JSON.stringify(mode));
    else localStorage.removeItem(MODE_KEY);
  } catch {
    // Storage disabled: the choice lasts for this visit only
  }
}

/**
 * Data saved before accounts existed lived under grove-data-v1. It becomes the
 * demo data (copied once, the old key is left as a backup), so nobody loses
 * tasks and nothing old is ever uploaded without the user importing it.
 */
export function migrateLegacyData(): void {
  try {
    if (localStorage.getItem(DEMO_STORAGE_KEY) !== null) return;
    const legacy = localStorage.getItem(LEGACY_STORAGE_KEY);
    if (legacy !== null) localStorage.setItem(DEMO_STORAGE_KEY, legacy);
  } catch {
    // Storage disabled: nothing to migrate
  }
}

export interface IdTokenClaims extends Account {
  /** Expiry, seconds since the epoch */
  exp: number;
}

/** Reads the claims of a Google ID token. Only for display and expiry; the API verifies it. */
export function decodeIdToken(jwt: string): IdTokenClaims | null {
  try {
    const part = jwt.split('.')[1];
    if (!part) return null;
    const b64 = part.replace(/-/g, '+').replace(/_/g, '/');
    const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
    const claims = JSON.parse(new TextDecoder().decode(bytes)) as Partial<IdTokenClaims>;
    const { exp } = claims;
    if (!isAccount(claims) || typeof exp !== 'number') return null;
    return { sub: claims.sub, email: claims.email, name: claims.name, exp };
  } catch {
    return null;
  }
}

/** Last signed-in account, so demo mode can offer a one-click way back */
export const LAST_ACCOUNT_KEY = 'grove-last-account-v1';

export function readLastAccount(): Account | null {
  try {
    const parsed = JSON.parse(localStorage.getItem(LAST_ACCOUNT_KEY) ?? 'null') as unknown;
    return isAccount(parsed) ? { sub: parsed.sub, email: parsed.email, name: parsed.name } : null;
  } catch {
    return null;
  }
}

export function writeLastAccount(account: Account | null): void {
  try {
    if (account) localStorage.setItem(LAST_ACCOUNT_KEY, JSON.stringify(account));
    else localStorage.removeItem(LAST_ACCOUNT_KEY);
  } catch {
    // Storage disabled
  }
}
