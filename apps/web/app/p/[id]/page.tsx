'use client';

import {useParams} from 'next/navigation';
import {useEffect, useState} from 'react';
import {Brand, PaymentStatus} from '../../../components/ui';
import {api, Payment} from '../../../lib/api';

/** Page publique d'une demande. La validation se fait uniquement dans l'application, après authentification. */
export default function PaymentPage() {
  const {id} = useParams<{id: string}>();
  const [payment, setPayment] = useState<Payment>();
  const [error, setError] = useState('');
  useEffect(() => {
    api<Payment>(`/v1/payments/requests/${encodeURIComponent(id)}`).then(setPayment, e => setError((e as Error).message));
  }, [id]);
  return (
    <main className="page">
      <section className="card">
        <Brand />
        {error ? <p className="error">{error}</p> : payment ? <PaymentStatus initial={payment} /> : <p className="muted center">Chargement…</p>}
      </section>
    </main>
  );
}
