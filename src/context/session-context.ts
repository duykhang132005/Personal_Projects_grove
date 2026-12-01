import { createContext, useContext } from 'react';
import type { Account, Mode } from '../data/session';

export interface SessionValue {
  mode: Mode;
  /** False when VITE_API_URL or VITE_GOOGLE_CLIENT_ID is missing */
  syncEnabled: boolean;
  /** Last signed-in account, offered from demo mode */
  lastAccount: Account | null;
  switchToDemo: () => void;
  switchToAccount: (account: Account) => void;
  /** Back to the welcome choice (from demo, to sign in) */
  chooseAgain: () => void;
  signOut: () => void;
}

export const SessionContext = createContext<SessionValue | null>(null);

export function useSession(): SessionValue {
  const value = useContext(SessionContext);
  if (!value) throw new Error('useSession must be used inside SessionContext');
  return value;
}
