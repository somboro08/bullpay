import React, {useEffect, useRef, useState} from 'react';
import {Animated, View} from 'react-native';
import {ArrowRight, Lock1, Mobile, SecuritySafe, Sms, Wallet3, WifiSquare} from 'iconsax-react-native';
import {api, getBaseUrl, serverIsConfigurable, setBaseUrl, Tokens, User} from '../core/api';
import {native} from '../core/native';
import {useSession} from '../core/session';
import {Appear, Button, Chips, ErrorText, Field, Screen, State, Txt} from '../ui/kit';
import {PinPad} from '../ui/PinPad';
import {icon, radius, space, usePalette} from '../ui/theme';

function Hero({icon: I, title, text}: {icon: typeof Lock1; title: string; text: string}) {
  const c = usePalette();
  return (
    <Appear style={{alignItems: 'center', gap: space.md, paddingVertical: space.lg}}>
      <View style={{width: 128, height: 128, borderRadius: radius.pill, backgroundColor: c.primary, alignItems: 'center', justifyContent: 'center'}}>
        <I size={icon.xl} color={c.onPrimary} variant="Bold" />
      </View>
      <Txt kind="title" center>{title}</Txt>
      <Txt color={c.soft} center>{text}</Txt>
    </Appear>
  );
}

export function Splash() {
  const c = usePalette();
  const v = useRef(new Animated.Value(0)).current;
  useEffect(() => {
    Animated.spring(v, {toValue: 1, useNativeDriver: true, bounciness: 12}).start();
  }, [v]);
  return (
    <View style={{flex: 1, backgroundColor: c.primary, alignItems: 'center', justifyContent: 'center'}}>
      <Animated.View style={{alignItems: 'center', gap: space.md, opacity: v, transform: [{scale: v}]}}>
        <Wallet3 size={96} color={c.onPrimary} variant="Bold" />
        <Txt kind="display" color={c.onPrimary}>BullPay</Txt>
      </Animated.View>
    </View>
  );
}

export function Offline() {
  const {retry, signOut} = useSession();
  return (
    <Screen footer={<Button label="Me déconnecter" tone="plain" onPress={signOut} />}>
      <State icon={WifiSquare} tone="danger" title="Serveur injoignable"
        text="Vos données restent protégées. Vérifiez votre connexion." action="Réessayer" onAction={retry} />
    </Screen>
  );
}

/** Numéro de téléphone, puis code reçu par e-mail ou par SMS. */
export function SignIn() {
  const c = usePalette();
  const {signIn} = useSession();
  const [step, setStep] = useState<'phone' | 'code'>('phone');
  const [phone, setPhone] = useState('+229');
  const [email, setEmail] = useState('');
  const [channels, setChannels] = useState({sms: true, email: true});
  const [channel, setChannel] = useState<'email' | 'sms'>('email');
  const [code, setCode] = useState('');
  const [devCode, setDevCode] = useState('');
  const [wait, setWait] = useState(0);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [resetPin, setResetPin] = useState(false);
  const [server, setServer] = useState<string | null>(null);

  // Le serveur dit quels envois sont configurés.
  useEffect(() => {
    // Attend la fin de la saisie de l'adresse avant d'interroger ce serveur.
    const t = setTimeout(async () => {
      if (server !== null) {
        if (!/^https?:\/\/[^/]+\.[^/]+/.test(server.trim())) return;
        await setBaseUrl(server);
      }
      api<{sms: boolean; email: boolean}>('/v1/auth/channels').then(found => {
        setChannels(found);
        setChannel(found.email ? 'email' : 'sms');
      }, () => {});
    }, server === null ? 0 : 800);
    return () => clearTimeout(t);
  }, [server]);
  useEffect(() => {
    native.secureGet('reset_pin').then(v => setResetPin(v === '1'));
  }, []);
  useEffect(() => {
    if (wait <= 0) {
      return;
    }
    const t = setTimeout(() => setWait(wait - 1), 1000);
    return () => clearTimeout(t);
  }, [wait]);

  const run = async (job: () => Promise<void>) => {
    setBusy(true);
    setError('');
    try {
      await job();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const request = () => run(async () => {
    if (server !== null) {
      await setBaseUrl(server);
    }
    const out = await api<{retry_in_seconds: number; dev_code?: string}>('/v1/auth/otp/request', 'POST',
      {phone, ...(channel === 'email' ? {email: email.trim()} : {})});
    setDevCode(out.dev_code ?? '');
    setWait(out.retry_in_seconds);
    setCode('');
    setStep('code');
  });
  const verify = () => run(async () => {
    const out = await api<{tokens: Tokens; user: User}>('/v1/auth/otp/verify', 'POST', {phone, code});
    await native.secureRemove('reset_pin');
    await signIn(out.tokens, out.user, resetPin);
  });

  if (step === 'phone') {
    return (
      <Screen footer={<Button label="Recevoir le code" icon={ArrowRight} busy={busy} disabled={phone.length < 9 || (channel === 'email' && !email.includes('@'))} onPress={request} />}>
        <Hero icon={Mobile} title="Votre numéro" text={channel === 'email' ? 'Nous vous envoyons un code de connexion par e-mail.' : "Nous vous envoyons un code par SMS pour vérifier qu'il est bien à vous."} />
        {channels.email && channels.sms ? (
          <Chips value={channel} onChange={setChannel} options={[{key: 'email', label: 'Code par e-mail'}, {key: 'sms', label: 'Code par SMS'}]} />
        ) : null}
        <Field label="Numéro avec l'indicatif du pays" value={phone} onChangeText={setPhone} keyboardType="phone-pad" autoFocus />
        {channel === 'email' ? (
          <Field label="Votre e-mail" value={email} onChangeText={setEmail} keyboardType="email-address" autoCapitalize="none" autoCorrect={false} />
        ) : null}
        <ErrorText message={error} />
        {serverIsConfigurable ? (
          server === null
            ? <Button label="Adresse du serveur" tone="plain" onPress={() => setServer(getBaseUrl())} />
            : <Field label="Adresse du serveur" value={server} onChangeText={setServer} autoCapitalize="none" autoCorrect={false} />
        ) : null}
      </Screen>
    );
  }
  return (
    <Screen footer={<>
      <Button label="Vérifier" busy={busy} disabled={code.length !== 6} onPress={verify} />
      <Button label={wait > 0 ? `Renvoyer dans ${wait} s` : 'Renvoyer le code'} tone="soft" disabled={wait > 0 || busy} onPress={request} />
      <Button label="Changer de numéro" tone="plain" onPress={() => { setStep('phone'); setError(''); }} />
    </>}>
      <Hero icon={Sms} title="Code reçu" text={`Saisissez les 6 chiffres envoyés à ${channel === 'email' ? email.trim() : phone}. ${channel === 'email' ? 'Pensez à regarder les indésirables.' : ''}`} />
      <Field label="Code à 6 chiffres" value={code} onChangeText={t => setCode(t.replace(/\D/g, '').slice(0, 6))}
        keyboardType="number-pad" autoComplete="sms-otp" autoFocus
        style={{fontSize: 34, textAlign: 'center', letterSpacing: 12}} />
      {devCode ? <Txt kind="small" color={c.soft} center>Mode test : le code est {devCode}</Txt> : null}
      <ErrorText message={error} />
    </Screen>
  );
}

export function ProfileStep() {
  const {updateUser, signOut} = useSession();
  const [first, setFirst] = useState('');
  const [last, setLast] = useState('');
  const [email, setEmail] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    setError('');
    try {
      updateUser(await api<User>('/v1/me', 'PUT', {first_name: first, last_name: last, email}));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Screen footer={<>
      <Button label="Continuer" icon={ArrowRight} busy={busy} disabled={!first.trim() || !last.trim()} onPress={save} />
      <Button label="Changer de numéro" tone="plain" onPress={signOut} />
    </>}>
      <Txt kind="title">Qui êtes-vous ?</Txt>
      <Field label="Prénom" value={first} onChangeText={setFirst} autoFocus />
      <Field label="Nom" value={last} onChangeText={setLast} />
      <Field label="E-mail (facultatif)" value={email} onChangeText={setEmail} keyboardType="email-address" autoCapitalize="none" />
      <ErrorText message={error} />
    </Screen>
  );
}

export function CreatePin() {
  const {pinCreated, signOut} = useSession();
  const [first, setFirst] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const enter = async (pin: string) => {
    if (!first) {
      setError('');
      setFirst(pin);
      return;
    }
    if (pin !== first) {
      setFirst('');
      setError('Les deux codes sont différents. Recommencez.');
      return;
    }
    setBusy(true);
    try {
      await api('/v1/me/pin', 'PUT', {pin});
      await native.askNotifications();
      await pinCreated(pin);
    } catch (e) {
      setFirst('');
      setError((e as Error).message);
      setBusy(false);
    }
  };
  return (
    <Screen footer={<Button label="Me déconnecter" tone="plain" onPress={signOut} />}>
      <Hero icon={SecuritySafe} title={first ? 'Confirmez votre PIN' : 'Créez votre PIN'}
        text="6 chiffres pour ouvrir BullPay et valider vos paiements. Ne le partagez jamais." />
      <ErrorText message={error} />
      <PinPad key={first ? 'confirm' : 'create'} onComplete={enter} busy={busy} />
    </Screen>
  );
}

export function Unlock() {
  const {user, unlock, signOut, biometricEnabled} = useSession();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const biometric = async () => {
    try {
      if (await native.sign('unlock', 'Déverrouiller BullPay')) {
        unlock();
      }
    } catch (e) {
      setError((e as Error).message);
    }
  };
  useEffect(() => {
    if (biometricEnabled) {
      biometric();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const check = async (pin: string) => {
    setBusy(true);
    setError('');
    try {
      await api('/v1/me/pin/verify', 'POST', {pin});
      unlock();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  };
  const forgot = async () => {
    await native.secureSet('reset_pin', '1');
    await signOut();
  };
  return (
    <Screen footer={<Button label="PIN oublié ?" tone="plain" onPress={forgot} />}>
      <Hero icon={Lock1} title={`Bonjour ${user?.first_name ?? ''}`} text="Saisissez votre PIN BullPay." />
      <ErrorText message={error} />
      <PinPad onComplete={check} busy={busy} onBiometric={biometricEnabled ? biometric : undefined} />
    </Screen>
  );
}
