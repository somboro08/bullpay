import React, {createContext, useCallback, useContext, useEffect, useRef, useState} from 'react';
import {AppState} from 'react-native';
import {api, restoreSession, setTokens, Tokens, User} from './api';
import {native} from './native';

export type Phase = 'loading' | 'signedOut' | 'needProfile' | 'needPin' | 'locked' | 'ready' | 'offline';

const LOCK_AFTER_MS = 60_000;

interface Session {
  phase: Phase;
  user?: User;
  biometricEnabled: boolean;
  signIn: (tokens: Tokens, user: User, resetPin?: boolean) => Promise<void>;
  signOut: () => Promise<void>;
  updateUser: (user: User) => void;
  pinCreated: (pin: string) => Promise<void>;
  enableBiometrics: (pin: string) => Promise<void>;
  unlock: () => void;
  retry: () => void;
}

const Context = createContext<Session>(null as unknown as Session);
export const useSession = () => useContext(Context);

const next = (u: User, resetPin?: boolean): Phase =>
  !u.first_name ? 'needProfile' : !u.has_pin || resetPin ? 'needPin' : 'ready';

export function SessionProvider({children}: {children: React.ReactNode}) {
  const [phase, setPhase] = useState<Phase>('loading');
  const [user, setUser] = useState<User>();
  const [biometricEnabled, setBiometricEnabled] = useState(false);
  const reset = useRef(false);
  const leftAt = useRef(0);

  const clear = useCallback(async () => {
    await setTokens(null);
    await native.secureRemove('biometric');
    setBiometricEnabled(false);
    setUser(undefined);
    setPhase('signedOut');
  }, []);

  const start = useCallback(async () => {
    setPhase('loading');
    if (!(await restoreSession(() => void clear()))) {
      setPhase('signedOut');
      return;
    }
    setBiometricEnabled((await native.secureGet('biometric')) === '1');
    try {
      const me = await api<User>('/v1/me');
      setUser(me);
      const step = next(me);
      setPhase(step === 'ready' ? 'locked' : step);
    } catch (e) {
      // Une session expirée a déjà ramené à l'accueil ; sinon on propose de réessayer.
      setPhase(p => (p === 'signedOut' ? p : 'offline'));
    }
  }, [clear]);

  useEffect(() => {
    start();
  }, [start]);

  useEffect(() => {
    const sub = AppState.addEventListener('change', state => {
      if (state === 'background') {
        leftAt.current = Date.now();
      } else if (state === 'active' && leftAt.current && Date.now() - leftAt.current > LOCK_AFTER_MS) {
        leftAt.current = 0;
        setPhase(p => (p === 'ready' ? 'locked' : p));
      }
    });
    return () => sub.remove();
  }, []);

  /** Enregistre l'appareil (notifications) sans bloquer l'application. */
  const registerDevice = useCallback(async () => {
    const push_token = await native.pushToken().catch(() => '');
    if (push_token) {
      await api('/v1/me/devices', 'POST', {platform: 'android', push_token}).catch(() => {});
    }
  }, []);

  useEffect(() => {
    if (phase === 'ready') {
      registerDevice();
    }
  }, [phase, registerDevice]);

  const enableBiometrics = useCallback(async (pin: string) => {
    const public_key_pem = await native.publicKey();
    if (!public_key_pem) {
      throw new Error('Ce téléphone ne permet pas de créer une clé biométrique.');
    }
    const push_token = await native.pushToken().catch(() => '');
    await api('/v1/me/devices', 'POST', {platform: 'android', push_token, public_key_pem, pin});
    await native.secureSet('biometric', '1');
    setBiometricEnabled(true);
  }, []);

  const value: Session = {
    phase, user, biometricEnabled, enableBiometrics,
    signIn: async (tokens, u, resetPin) => {
      await setTokens(tokens);
      reset.current = !!resetPin;
      setUser(u);
      setPhase(next(u, resetPin));
    },
    signOut: async () => {
      await api('/v1/auth/logout', 'POST', {}).catch(() => {});
      await clear();
    },
    updateUser: u => {
      setUser(u);
      setPhase(p => (p === 'needProfile' ? next(u, reset.current) : p));
    },
    pinCreated: async pin => {
      reset.current = false;
      if (await native.canUseBiometrics()) {
        await enableBiometrics(pin).catch(() => {}); // activable ensuite dans Sécurité
      }
      setUser(u => u && {...u, has_pin: true});
      setPhase('ready');
    },
    unlock: () => setPhase('ready'),
    retry: start,
  };
  return <Context.Provider value={value}>{children}</Context.Provider>;
}
