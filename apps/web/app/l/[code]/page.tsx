'use client';

import {useParams} from 'next/navigation';
import {FormEvent, useEffect, useState} from 'react';
import {Brand, PaymentStatus, PhoneField, Rails, useRails} from '../../../components/ui';
import {api, money, Payment} from '../../../lib/api';

interface PublicLink {title: string; description: string; merchant_name: string; amount_minor: number; currency: string; available: boolean}

export default function LinkPage() {
  const {code} = useParams<{code: string}>();
  const [link, setLink] = useState<PublicLink>();
  const [payment, setPayment] = useState<Payment>();
  const [phone, setPhone] = useState('+229');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const rails = useRails();

  useEffect(() => {
    api<PublicLink>(`/v1/public/links/${encodeURIComponent(code)}`).then(setLink, e => setError((e as Error).message));
  }, [code]);

  async function pay(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      setPayment(await api<Payment>(`/v1/public/links/${encodeURIComponent(code)}/pay`, {method: 'POST', body: {phone, rail: rails.rail}}));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="page">
      <section className="card stack">
        <Brand />
        {payment ? (
          <PaymentStatus initial={payment} />
        ) : link ? (
          <form className="stack center" onSubmit={pay}>
            <p className="who">{link.merchant_name}</p>
            <p className="amount">{money(link.amount_minor, link.currency)}</p>
            <p>{link.title}</p>
            {link.description && <p className="muted">{link.description}</p>}
            {link.available ? (
              <>
                <PhoneField value={phone} onChange={setPhone} />
                <Rails {...rails} />
                <button className="btn" disabled={busy || phone.length < 9}>{busy ? 'Envoi…' : 'Payer'}</button>
              </>
            ) : (
              <p className="error">Ce lien n’est plus disponible.</p>
            )}
          </form>
        ) : !error ? (
          <p className="muted center">Chargement…</p>
        ) : null}
        {error && <p className="error">{error}</p>}
      </section>
    </main>
  );
}
