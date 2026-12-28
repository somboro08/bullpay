'use client';

import {FormEvent, useCallback, useEffect, useState} from 'react';
import {Badge, Brand, Rails, useRails} from '../../components/ui';
import {api, money, Payment} from '../../lib/api';

type Tab = 'payments' | 'links' | 'orders' | 'webhooks';
interface Stats {total_count: number; pending_count: number; approved_count: number; approved_volume_minor: number; currency: string}
interface Link {code: string; title: string; amount_minor: number; currency: string; uses: number; disabled: boolean; url: string}
interface Order {id: string; status: string; total_minor: number; currency: string; phone: string; lines: {title: string; quantity: number}[]}
interface Delivery {id: string; event_type: string; target_url: string; attempts: number; delivered_at?: string; dead: boolean}
interface Page<T> {items: T[] | null; total: number}

const TABS: {key: Tab; label: string; path: string}[] = [
  {key: 'payments', label: 'Paiements', path: '/v1/payments/requests?limit=50'},
  {key: 'links', label: 'Liens', path: '/v1/links?limit=50'},
  {key: 'orders', label: 'Commandes', path: '/v1/orders?limit=50'},
  {key: 'webhooks', label: 'Webhooks', path: '/v1/webhooks/deliveries?limit=50'},
];

export default function Dashboard() {
  const [key, setKey] = useState('');
  const [draft, setDraft] = useState('');
  const [tab, setTab] = useState<Tab>('payments');
  const [stats, setStats] = useState<Stats>();
  const [rows, setRows] = useState<{tab: Tab; items: unknown[]}>();
  const [error, setError] = useState('');

  // La clé reste dans cet onglet uniquement.
  useEffect(() => setKey(sessionStorage.getItem('bp_key') ?? ''), []);

  const load = useCallback(async () => {
    if (!key) return;
    try {
      const [s, list] = await Promise.all([
        api<Stats>('/v1/payments/stats', {key}),
        api<Page<unknown>>(TABS.find(t => t.key === tab)!.path, {key}),
      ]);
      setStats(s);
      setRows({tab, items: list.items ?? []});
      setError('');
    } catch (e) {
      setError((e as Error).message);
    }
  }, [key, tab]);

  useEffect(() => {
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  }, [load]);

  const save = (value: string) => {
    sessionStorage.setItem('bp_key', value);
    setKey(value);
    setStats(undefined);
    setRows(undefined);
    setError('');
  };

  if (!key) {
    return (
      <main className="page">
        <form className="card stack" onSubmit={e => { e.preventDefault(); save(draft.trim()); }}>
          <Brand />
          <h1>Espace marchand</h1>
          <p className="muted">Réservé aux vendeurs. Votre clé se crée dans l’application BullPay : Studio, puis « Clé pour le site web ». Les acheteurs n’ont besoin d’aucune clé.</p>
          <label className="field">
            Clé API
            <input type="password" autoComplete="off" value={draft} onChange={e => setDraft(e.target.value)} />
          </label>
          <button className="btn" disabled={!draft.trim()}>Entrer</button>
        </form>
      </main>
    );
  }

  const act = async (job: () => Promise<unknown>) => {
    try {
      await job();
      await load();
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const items = rows?.tab === tab ? rows.items : undefined;

  return (
    <main className="wide stack">
      <div className="row">
        <div className="grow"><Brand /></div>
        <button className="btn soft" onClick={() => save('')}>Quitter</button>
      </div>
      {error && <p className="error">{error}</p>}
      {stats && (
        <div className="stats">
          <div className="card"><p className="muted">Encaissé</p><p className="amount">{money(stats.approved_volume_minor, stats.currency)}</p></div>
          <div className="card"><p className="muted">Payés</p><p className="amount">{stats.approved_count}</p></div>
          <div className="card"><p className="muted">En attente</p><p className="amount">{stats.pending_count}</p></div>
        </div>
      )}
      {tab === 'payments' && <NewPayment apiKey={key} done={load} />}
      {tab === 'links' && <NewLink apiKey={key} done={load} />}
      <section className="card">
        <div className="tabs" role="tablist">
          {TABS.map(t => <button key={t.key} role="tab" className="tab" aria-selected={tab === t.key} onClick={() => setTab(t.key)}>{t.label}</button>)}
        </div>
        {!items ? <p className="muted">Chargement…</p> : items.length === 0 ? <p className="muted">Rien à afficher pour l’instant.</p> : (
          <div className="list">
            {tab === 'payments' && (items as Payment[]).map(p => (
              <div key={p.id}>
                <div><p className="who">{p.description}</p><p className="muted">{p.merchant_ref} · {p.customer_ref || 'sans numéro'}</p></div>
                <div className="row">
                  <span className="who">{money(p.amount_minor, p.currency)}</span>
                  <Badge status={p.status} />
                  {p.status === 'PENDING' && (
                    <button className="btn danger" onClick={() => act(() => api(`/v1/payments/requests/${p.id}/cancel`, {method: 'POST', key}))}>Annuler</button>
                  )}
                  <a href={`/p/${p.id}`}>Voir</a>
                </div>
              </div>
            ))}
            {tab === 'links' && (items as Link[]).map(l => (
              <div key={l.code}>
                <div><p className="who">{l.title}</p><a href={`/l/${l.code}`}>{l.url}</a></div>
                <div className="row">
                  <span className="who">{money(l.amount_minor, l.currency)}</span>
                  <span className="muted">{l.uses} paiement(s)</span>
                  {l.disabled ? <span className="badge muted">Désactivé</span> : (
                    <button className="btn danger" onClick={() => confirm('Désactiver ce lien ?') && act(() => api(`/v1/links/${l.code}/disable`, {method: 'POST', key}))}>Désactiver</button>
                  )}
                </div>
              </div>
            ))}
            {tab === 'orders' && (items as Order[]).map(o => (
              <div key={o.id}>
                <div><p className="who">{o.lines.map(l => `${l.quantity} × ${l.title}`).join(', ')}</p><p className="muted">{o.phone}</p></div>
                <div className="row">
                  <span className="who">{money(o.total_minor, o.currency)}</span>
                  <span className={`badge ${o.status === 'PAID' ? 'ok' : o.status === 'CANCELLED' ? 'muted' : 'warn'}`}>
                    {o.status === 'PAID' ? 'Payée' : o.status === 'CANCELLED' ? 'Annulée' : 'En attente'}
                  </span>
                </div>
              </div>
            ))}
            {tab === 'webhooks' && (items as Delivery[]).map(d => (
              <div key={d.id}>
                <div><p className="who">{d.event_type}</p><p className="muted">{d.target_url}</p></div>
                <span className={`badge ${d.delivered_at ? 'ok' : d.dead ? 'ko' : 'warn'}`}>
                  {d.delivered_at ? 'Livré' : d.dead ? 'Abandonné' : `Nouvel essai (${d.attempts})`}
                </span>
              </div>
            ))}
          </div>
        )}
      </section>
    </main>
  );
}

/** Montants saisis en XOF (sans décimales). */
function NewPayment({apiKey, done}: {apiKey: string; done: () => void}) {
  const [form, setForm] = useState({amount: '', description: '', phone: '+229'});
  const [message, setMessage] = useState('');
  const [busy, setBusy] = useState(false);
  const rails = useRails();
  // Une même saisie garde la même clé : un double envoi ne crée qu'une demande.
  const [attempt, setAttempt] = useState(() => `web-${Date.now()}`);
  const set = (k: keyof typeof form) => (e: {target: {value: string}}) => {
    setForm({...form, [k]: e.target.value});
    setAttempt(`web-${Date.now()}`);
  };
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setMessage('');
    try {
      await api('/v1/payments/requests', {
        method: 'POST', key: apiKey, headers: {'Idempotency-Key': attempt},
        body: {amount_minor: Number(form.amount), currency: 'XOF', merchant_ref: attempt, description: form.description,
          customer_ref: form.phone.length > 8 ? form.phone : '', settlement_rail: rails.rail},
      });
      setMessage('Demande envoyée.');
      done();
    } catch (err) {
      setMessage((err as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <form className="card stack" onSubmit={submit}>
      <h2>Demander un paiement</h2>
      <div className="row">
        <label className="field grow">Motif<input required value={form.description} onChange={set('description')} /></label>
        <label className="field grow">Montant en XOF<input required inputMode="numeric" pattern="[1-9][0-9]*" value={form.amount} onChange={set('amount')} /></label>
        <label className="field grow">Numéro du client<input type="tel" value={form.phone} onChange={set('phone')} /></label>
      </div>
      <Rails {...rails} />
      <button className="btn" disabled={busy}>Envoyer la demande</button>
      {message && <p role="status">{message}</p>}
    </form>
  );
}

function NewLink({apiKey, done}: {apiKey: string; done: () => void}) {
  const [title, setTitle] = useState('');
  const [amount, setAmount] = useState('');
  const [message, setMessage] = useState('');
  async function submit(e: FormEvent) {
    e.preventDefault();
    try {
      await api('/v1/links', {method: 'POST', key: apiKey, body: {title, amount_minor: Number(amount), currency: 'XOF', max_uses: 0}});
      setTitle('');
      setAmount('');
      setMessage('Lien créé.');
      done();
    } catch (err) {
      setMessage((err as Error).message);
    }
  }
  return (
    <form className="card stack" onSubmit={submit}>
      <h2>Créer un lien</h2>
      <div className="row">
        <label className="field grow">Titre<input required value={title} onChange={e => setTitle(e.target.value)} /></label>
        <label className="field grow">Montant en XOF<input required inputMode="numeric" pattern="[1-9][0-9]*" value={amount} onChange={e => setAmount(e.target.value)} /></label>
      </div>
      <button className="btn">Créer</button>
      {message && <p role="status">{message}</p>}
    </form>
  );
}
