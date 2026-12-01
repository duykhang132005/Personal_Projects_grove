import { useEffect, useRef, useState } from 'react';
import { renderGoogleButton } from '../data/google';

/** Google's own sign-in button; shows a retry when the script cannot load */
export function GoogleButton({ width = 240 }: { width?: number }) {
  const slot = useRef<HTMLDivElement>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const el = slot.current;
    if (!el) return;
    let live = true;
    renderGoogleButton(el, width).catch(() => {
      if (live) setFailed(true);
    });
    return () => {
      live = false;
    };
  }, [attempt, width]);

  if (failed) {
    return (
      <p className="muted-hint">
        Google sign-in could not load. Check your connection.{' '}
        <button
          type="button"
          className="btn btn-ghost btn-sm"
          onClick={() => {
            setFailed(false);
            setAttempt((n) => n + 1);
          }}
        >
          Try again
        </button>
      </p>
    );
  }
  return <div ref={slot} className="google-btn-slot" />;
}
