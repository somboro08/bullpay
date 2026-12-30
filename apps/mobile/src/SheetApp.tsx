import React from 'react';
import {Linking} from 'react-native';
import {SessionProvider, useSession} from './core/session';
import {native} from './core/native';
import {RequestSheet, paymentIdFrom} from './screens/request';
import {Button, Sheet, Skeleton, Txt} from './ui/kit';

function Content({url}: {url?: string}) {
  const {phase, retry} = useSession();
  const id = paymentIdFrom(url ?? null);
  const close = () => native.closeSheet();

  // Pas de déverrouillage préalable : valider demande déjà le PIN ou l'empreinte.
  if (id && (phase === 'ready' || phase === 'locked')) {
    return <RequestSheet key={id} id={id} onClose={close} />;
  }
  return (
    <Sheet onClose={close}>
      {phase === 'loading' ? <Skeleton rows={3} /> : phase === 'offline' ? (
        <>
          <Txt kind="label" center>Pas de connexion au serveur.</Txt>
          <Button label="Réessayer" onPress={retry} />
        </>
      ) : (
        <>
          <Txt kind="label" center>{id ? 'Connectez-vous à BullPay pour valider ce paiement.' : 'Ce lien n’est pas reconnu.'}</Txt>
          <Button label="Ouvrir BullPay" onPress={() => native.openApp()} />
          {url?.startsWith('https://') ? <Button label="Voir la page web" tone="soft" onPress={() => Linking.openURL(url).then(close)} /> : null}
        </>
      )}
    </Sheet>
  );
}

/** Racine de la feuille flottante (SheetActivity). */
export default function SheetApp({url}: {url?: string}) {
  return (
    <SessionProvider>
      <Content url={url} />
    </SessionProvider>
  );
}
