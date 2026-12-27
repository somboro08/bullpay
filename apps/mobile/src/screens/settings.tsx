import React, {useState} from 'react';
import {Alert, View} from 'react-native';
import {FingerScan, InfoCircle, Lock1, Mobile, Notification, Trash} from 'iconsax-react-native';
import {api, User} from '../core/api';
import {native} from '../core/native';
import {useSession} from '../core/session';
import {useLoad} from '../core/useLoad';
import {useNav} from '../nav/navigator';
import {Button, ErrorText, Field, Header, Row, Screen, Sheet, Skeleton, Txt} from '../ui/kit';
import {PinPad} from '../ui/PinPad';
import {space} from '../ui/theme';

export function Account() {
  const nav = useNav();
  const {user, updateUser} = useSession();
  const [first, setFirst] = useState(user?.first_name ?? '');
  const [last, setLast] = useState(user?.last_name ?? '');
  const [email, setEmail] = useState(user?.email ?? '');
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    setError('');
    setMessage('');
    try {
      updateUser(await api<User>('/v1/me', 'PUT', {first_name: first, last_name: last, email}));
      setMessage('Profil enregistré.');
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Screen header={<Header title="Mon compte" onBack={nav.back} />} footer={<Button label="Enregistrer" busy={busy} onPress={save} />}>
      <Txt kind="heading">{user?.phone}</Txt>
      <Field label="Prénom" value={first} onChangeText={setFirst} />
      <Field label="Nom" value={last} onChangeText={setLast} />
      <Field label="E-mail (facultatif)" value={email} onChangeText={setEmail} keyboardType="email-address" autoCapitalize="none" />
      <ErrorText message={error} />
      {message ? <Txt kind="label" center>{message}</Txt> : null}
    </Screen>
  );
}

interface SessionInfo {id: string; created_at: string; current: boolean}

export function Security() {
  const nav = useNav();
  const {biometricEnabled, enableBiometrics, signOut} = useSession();
  const sessions = useLoad(() => api<{items: SessionInfo[]}>('/v1/me/sessions'));
  const [asking, setAsking] = useState<'biometric' | 'delete' | null>(null);
  const [error, setError] = useState('');

  const changePin = () => Alert.alert('Changer le PIN', 'Nous allons vérifier votre numéro par SMS, puis vous choisirez un nouveau PIN. Vos autres appareils seront déconnectés.', [
    {text: 'Annuler', style: 'cancel'},
    {text: 'Continuer', onPress: async () => { await native.secureSet('reset_pin', '1'); await signOut(); }},
  ]);
  const withPin = async (pin: string) => {
    setError('');
    try {
      if (asking === 'biometric') {
        await enableBiometrics(pin);
      } else {
        await api('/v1/me', 'DELETE', {pin});
        await signOut();
      }
      setAsking(null);
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const revoke = async (id: string) => {
    try {
      await api(`/v1/me/sessions/${id}`, 'DELETE', {});
      await sessions.reload();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const remove = () => Alert.alert('Supprimer mon compte ?', 'Vos données personnelles sont effacées. Les écritures des paiements sont conservées. Action définitive.', [
    {text: 'Annuler', style: 'cancel'},
    {text: 'Continuer', style: 'destructive', onPress: () => setAsking('delete')},
  ]);

  return (
    <Screen padded={false} header={<Header title="Sécurité" onBack={nav.back} />}>
      <View>
        <Row icon={Lock1} title="Changer mon PIN" detail="Vérification par SMS" onPress={changePin} />
        <Row icon={FingerScan} tone={biometricEnabled ? 'ok' : 'muted'} title="Empreinte ou visage"
          detail={biometricEnabled ? 'Activé sur ce téléphone' : 'Toucher pour activer'}
          onPress={biometricEnabled ? undefined : () => setAsking('biometric')} />
      </View>
      <Txt kind="heading" style={{paddingHorizontal: space.md}}>Appareils connectés</Txt>
      {!sessions.data && !sessions.error ? <View style={{padding: space.md}}><Skeleton rows={2} /></View> : null}
      <View>
        {sessions.data?.items.map(s => (
          <Row key={s.id} icon={Mobile} tone={s.current ? 'ok' : 'warn'} title={s.current ? 'Ce téléphone' : 'Autre appareil'}
            detail={`Connecté le ${new Date(s.created_at).toLocaleDateString('fr-FR')}`}
            note={s.current ? undefined : 'Déconnecter'} onPress={s.current ? undefined : () => revoke(s.id)} />
        ))}
      </View>
      <View style={{padding: space.md, gap: space.md}}>
        <ErrorText message={error || sessions.error} />
        <Button label="Supprimer mon compte" icon={Trash} tone="danger" onPress={remove} />
      </View>
      {asking ? (
        <Sheet onClose={() => setAsking(null)}>
          <Txt kind="heading" center>Saisissez votre PIN</Txt>
          <ErrorText message={error} />
          <PinPad onComplete={withPin} />
        </Sheet>
      ) : null}
    </Screen>
  );
}

export function Notifications() {
  const nav = useNav();
  const {data, reload} = useLoad(() => native.notificationsEnabled(), [], 3000);
  return (
    <Screen padded={false} header={<Header title="Notifications" onBack={nav.back} />}>
      <Row icon={Notification} tone={data ? 'ok' : 'warn'} title={data ? 'Activées' : 'Désactivées'}
        detail="Elles vous préviennent quand une demande de paiement arrive." />
      <View style={{padding: space.md}}>
        <Button label="Ouvrir les réglages du téléphone" onPress={() => native.openNotificationSettings().then(() => reload())} />
      </View>
    </Screen>
  );
}

export function Help() {
  const nav = useNav();
  const items: [string, string][] = [
    ['Valider un paiement', "Ouvrez la demande, vérifiez le marchand et le montant, puis confirmez avec l'empreinte ou le PIN."],
    ['Fermer n’est pas refuser', 'La demande reste dans Validation jusqu’à son expiration.'],
    ['Paiement « En cours »', 'La réponse de l’opérateur n’est pas encore arrivée. Ne payez pas une deuxième fois.'],
    ['Sécurité', 'BullPay ne vous demande jamais votre PIN Mobile Money ni un code reçu par SMS au téléphone.'],
  ];
  return (
    <Screen padded={false} header={<Header title="Aide" onBack={nav.back} />}>
      <View>{items.map(([title, detail]) => <Row key={title} icon={InfoCircle} title={title} detail={detail} />)}</View>
    </Screen>
  );
}
