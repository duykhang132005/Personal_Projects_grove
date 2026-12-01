import { useCallback, useEffect, useMemo, useState } from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';
import { GroveProvider } from './context/GroveContext';
import { useGrove } from './context/useGrove';
import { Layout } from './components/Layout';
import { LoadingScreen } from './components/LoadingScreen';
import { Today } from './pages/Today';
import { Calendar } from './pages/Calendar';
import { List } from './pages/List';
import { TaskDetail } from './pages/TaskDetail';
import { Projects } from './pages/Projects';
import { Garden } from './pages/Garden';
import { Emporium } from './pages/Emporium';
import { Welcome } from './components/Welcome';
import { SYNC_ENABLED } from './data/config';
import { onSignIn, signOutOfGoogle } from './data/google';
import {
  migrateLegacyData,
  readLastAccount,
  readMode,
  storageKeyFor,
  writeLastAccount,
  writeMode,
  type Account,
  type Mode,
} from './data/session';
import { SessionContext, type SessionValue } from './context/session-context';

function AppRoutes() {
  const { ready } = useGrove();
  const [showLoader, setShowLoader] = useState(true);
  const fading = ready && showLoader;

  useEffect(() => {
    if (!ready) return;
    const t = window.setTimeout(() => setShowLoader(false), 380);
    return () => window.clearTimeout(t);
  }, [ready]);

  return (
    <>
      {showLoader && <LoadingScreen fading={fading} />}
      {!showLoader && (
        <BrowserRouter basename={import.meta.env.BASE_URL}>
          <Routes>
            <Route element={<Layout />}>
              <Route index element={<Today />} />
              <Route path="calendar" element={<Calendar />} />
              <Route path="list" element={<List />} />
              <Route path="projects" element={<Projects />} />
              <Route path="garden" element={<Garden />} />
              <Route path="emporium" element={<Emporium />} />
              <Route path="task/:id" element={<TaskDetail />} />
              <Route path="*" element={<Navigate to="/" replace />} />
            </Route>
          </Routes>
        </BrowserRouter>
      )}
    </>
  );
}

function initialMode(): Mode | null {
  migrateLegacyData();
  // Without sync settings there is only the browser-only demo, as before
  if (!SYNC_ENABLED) return { kind: 'demo' };
  return readMode();
}

export default function App() {
  const [mode, setModeState] = useState<Mode | null>(initialMode);
  const [lastAccount, setLastAccount] = useState<Account | null>(() =>
    SYNC_ENABLED ? readLastAccount() : null
  );
  const setMode = useCallback((next: Mode | null) => {
    writeMode(next);
    setModeState(next);
  }, []);

  const switchToAccount = useCallback(
    (account: Account) => {
      writeLastAccount(account);
      setLastAccount(account);
      setMode({ kind: 'account', ...account });
    },
    [setMode]
  );

  // A Google sign-in from the welcome screen, or a re-sign-in as someone else
  useEffect(() => {
    if (!SYNC_ENABLED) return;
    return onSignIn((token) => {
      if (mode?.kind === 'demo') return;
      if (mode?.kind === 'account' && mode.sub === token.sub) return;
      switchToAccount({ sub: token.sub, email: token.email, name: token.name });
    });
  }, [mode, switchToAccount]);

  const session = useMemo<SessionValue | null>(
    () =>
      mode && {
        mode,
        syncEnabled: SYNC_ENABLED,
        lastAccount,
        switchToDemo: () => setMode({ kind: 'demo' }),
        switchToAccount,
        chooseAgain: () => setMode(null),
        signOut: () => {
          signOutOfGoogle();
          writeLastAccount(null);
          setLastAccount(null);
          setMode(null);
        },
      },
    [mode, lastAccount, setMode, switchToAccount]
  );

  if (!session) return <Welcome onDemo={() => setMode({ kind: 'demo' })} />;

  const key = storageKeyFor(session.mode);
  return (
    <SessionContext.Provider value={session}>
      {/* A new key remounts the provider, so each mode loads its own data */}
      <GroveProvider
        key={key}
        storageKey={key}
        seed={session.mode.kind === 'demo'}
        account={session.mode.kind === 'account' ? session.mode : null}
      >
        <AppRoutes />
      </GroveProvider>
    </SessionContext.Provider>
  );
}
