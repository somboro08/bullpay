import React from 'react';
import {View} from 'react-native';
import {Mobile, Warning2} from 'iconsax-react-native';
import {api, Provider} from '../core/api';
import {useLoad} from '../core/useLoad';
import {useSession} from '../core/session';
import {Appear, Card, Row, Screen, Skeleton, State, Txt} from '../ui/kit';
import {space, usePalette} from '../ui/theme';

/** Moyens de paiement : on n'affiche comme disponible que ce que le serveur sait réellement faire. */
export function PayTab() {
  const c = usePalette();
  const {user} = useSession();
  const {data, error, busy, reload} = useLoad(() => api<{items: Provider[]; default: string}>('/v1/providers'));
  return (
    <Screen padded={false} refreshing={busy} onRefresh={reload}>
      <View style={{padding: space.md}}>
        <Card>
          <Txt kind="small" color={c.soft}>Votre numéro BullPay</Txt>
          <Txt kind="title">{user?.phone}</Txt>
          <Txt kind="small" color={c.soft}>Les demandes envoyées à ce numéro arrivent sur ce téléphone.</Txt>
        </Card>
      </View>
      {!data && !error ? <View style={{padding: space.md}}><Skeleton /></View> : null}
      {error ? <State icon={Warning2} tone="danger" title="Impossible de charger" text={error} action="Réessayer" onAction={reload} /> : null}
      <View>
        {data?.items.map((p, i) => (
          <Appear key={p.rail} delay={i * 50}>
            <Row icon={Mobile} tone={p.available ? 'ok' : 'muted'} title={p.name}
              detail={p.note || (p.available ? 'Confirmation de votre opérateur sur ce numéro.' : "Pas encore configuré.")}
              note={p.available ? (p.rail === data.default ? 'Par défaut' : 'Disponible') : 'Indisponible'} />
          </Appear>
        ))}
      </View>
    </Screen>
  );
}
