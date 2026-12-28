import React, {useState} from 'react';
import {View} from 'react-native';
import {Calendar, Notification, Receipt21, TickCircle, Warning2} from 'iconsax-react-native';
import {api, Page, Payment, Status} from '../core/api';
import {money, statusInfo, when} from '../core/format';
import {native} from '../core/native';
import {useLoad} from '../core/useLoad';
import {useNav} from '../nav/navigator';
import {Appear, Button, Chips, Field, Header, Row, Screen, Segmented, Skeleton, State, Txt} from '../ui/kit';
import {space, usePalette} from '../ui/theme';

export function PaymentRow({payment, onPress, delay = 0}: {payment: Payment; onPress: () => void; delay?: number}) {
  const info = statusInfo[payment.status];
  return (
    <Appear delay={Math.min(delay, 8) * 40}>
      <Row icon={info.icon} tone={info.tone} title={payment.merchant_name} detail={`${payment.description}\n${when(payment.created_at)}`}
        value={money(payment.amount_minor, payment.currency)} note={info.label} onPress={onPress} />
    </Appear>
  );
}

const PREVIEW = 5;
const PAGE = 20;

function Pending({open, all}: {open: (id: string) => void; all?: boolean}) {
  const nav = useNav();
  const [limit, setLimit] = useState(all ? PAGE : PREVIEW);
  const {data, error, busy, reload} = useLoad(
    () => api<Page<Payment>>(`/v1/me/activity?status=PENDING&limit=${limit}`), [limit], 8000);
  return (
    <Screen padded={false} refreshing={busy} onRefresh={reload}>
      {!data && !error ? <View style={{padding: space.md}}><Skeleton /></View> : null}
      {error && !data ? <State icon={Warning2} tone="danger" title="Impossible de charger" text={error} action="Réessayer" onAction={reload} /> : null}
      {data?.items.length === 0 ? <State icon={TickCircle} title="Rien à valider" text="Les demandes de paiement adressées à votre numéro apparaîtront ici." /> : null}
      <View>{data?.items.map((p, i) => <PaymentRow key={p.id} payment={p} delay={i} onPress={() => open(p.id)} />)}</View>
      {data && data.total > data.items.length ? (
        <View style={{padding: space.md}}>
          <Button tone="soft" label={all ? 'Afficher plus' : `Voir tout (${data.total})`}
            onPress={() => (all ? setLimit(limit + PAGE) : nav.push('pending'))} />
        </View>
      ) : null}
    </Screen>
  );
}

type Period = 'all' | '7' | '30' | '90';

function History() {
  const c = usePalette();
  const nav = useNav();
  const [status, setStatus] = useState<Status | 'all'>('all');
  const [period, setPeriod] = useState<Period>('all');
  const [query, setQuery] = useState('');
  const [limit, setLimit] = useState(PAGE);
  const {data, error, busy, reload} = useLoad(() => {
    const params = [`limit=${limit}`];
    if (status !== 'all') params.push(`status=${status}`);
    if (period !== 'all') params.push(`since=${new Date(Date.now() - Number(period) * 864e5).toISOString().replace(/\.\d+Z$/, 'Z')}`);
    if (query.trim()) params.push(`q=${encodeURIComponent(query.trim())}`);
    return api<Page<Payment>>(`/v1/me/activity?${params.join('&')}`);
  }, [status, period, query, limit]);
  return (
    <Screen padded={false} refreshing={busy} onRefresh={reload}>
      <View style={{padding: space.md, paddingBottom: 0, gap: space.sm}}>
        <Field label="Rechercher (marchand, motif, référence)" value={query} onChangeText={setQuery} />
        <Chips<Status | 'all'> value={status} onChange={setStatus} options={[
          {key: 'all', label: 'Tous'}, {key: 'APPROVED', label: 'Payés'}, {key: 'PROCESSING', label: 'En cours'},
          {key: 'REJECTED', label: 'Refusés'}, {key: 'FAILED', label: 'Échoués'}, {key: 'EXPIRED', label: 'Expirés'},
        ]} />
        <Chips<Period> value={period} onChange={setPeriod} options={[
          {key: 'all', label: 'Depuis le début'}, {key: '7', label: '7 jours'}, {key: '30', label: '30 jours'}, {key: '90', label: '3 mois'},
        ]} />
      </View>
      {!data && !error ? <View style={{padding: space.md}}><Skeleton /></View> : null}
      {error ? <State icon={Warning2} tone="danger" title="Impossible de charger" text={error} action="Réessayer" onAction={reload} /> : null}
      {data?.items.length === 0 ? <State icon={Receipt21} title="Aucun paiement" text="Aucun résultat pour ces filtres." /> : null}
      <View>{data?.items.map((p, i) => <PaymentRow key={p.id} payment={p} delay={i} onPress={() => nav.push('payment', {id: p.id})} />)}</View>
      {data && data.total > data.items.length ? (
        <View style={{padding: space.md}}><Button tone="soft" label="Afficher plus" onPress={() => setLimit(limit + PAGE)} /></View>
      ) : null}
      {data ? <Txt kind="small" color={c.soft} center style={{padding: space.sm}}>{data.total} paiement(s)</Txt> : null}
    </Screen>
  );
}

/** Montre l'idée : une notification ouvre le paiement par-dessus l'application en cours. */
function DemoButton() {
  const [sent, setSent] = useState(false);
  const start = async () => {
    await native.askNotifications();
    await native.showDemoPayment(6);
    setSent(true);
    setTimeout(() => setSent(false), 6000);
  };
  return (
    <View style={{padding: space.md, paddingBottom: 0}}>
      <Button tone="soft" icon={Notification} disabled={sent} onPress={start}
        label={sent ? 'Ouvrez une autre application…' : 'Démo : recevoir un paiement'} />
    </View>
  );
}

export function HomeTab({open}: {open: (id: string) => void}) {
  const [tab, setTab] = useState<'pending' | 'history'>('pending');
  return (
    <View style={{flex: 1}}>
      <Segmented value={tab} onChange={setTab} options={[{key: 'pending', label: 'Validation'}, {key: 'history', label: 'Historique'}]} />
      {native.demo && tab === 'pending' ? <DemoButton /> : null}
      {tab === 'pending' ? <Pending open={open} /> : <History />}
    </View>
  );
}

export function AllPending({open}: {open: (id: string) => void}) {
  const nav = useNav();
  return (
    <View style={{flex: 1}}>
      <Header title="À valider" onBack={nav.back} />
      <Pending all open={open} />
    </View>
  );
}

export function PaymentDetail({id}: {id: string}) {
  const c = usePalette();
  const nav = useNav();
  const {data: p, error, busy, reload} = useLoad(() => api<Payment>(`/v1/me/payments/${encodeURIComponent(id)}`), [id]);
  const info = p && statusInfo[p.status];
  return (
    <Screen padded={false} header={<Header title="Détail" onBack={nav.back} />} refreshing={busy} onRefresh={reload}>
      {!p && !error ? <View style={{padding: space.md}}><Skeleton /></View> : null}
      {error ? <State icon={Warning2} tone="danger" title="Impossible de charger" text={error} action="Réessayer" onAction={reload} /> : null}
      {p && info ? (
        <Appear>
          <View style={{alignItems: 'center', padding: space.lg, gap: space.xs, backgroundColor: c.bg}}>
            <Txt kind="heading" center>{p.merchant_name}</Txt>
            <Txt kind="display" center>{money(p.amount_minor, p.currency)}</Txt>
            <Txt color={c.soft} center>{p.description}</Txt>
          </View>
          <Row icon={Calendar} tone="muted" title="Demande créée" detail={when(p.created_at)} />
          <Row icon={info.icon} tone={info.tone} title={info.label}
            detail={p.resolved_at ? when(p.resolved_at) : p.status === 'PENDING' ? `Valable jusqu'au ${when(p.expires_at)}` : 'En attente de confirmation'} />
          <Row icon={Receipt21} tone="muted" title="Référence" detail={p.id} />
        </Appear>
      ) : null}
    </Screen>
  );
}
