'use client';

import {ShieldTick} from 'iconsax-react';
import {useEffect, useState} from 'react';
import {API_BASE, isFinal, money, Payment, STATUS, Status} from '../lib/api';

export function Brand() {
  return (
    <div className="brand">
      <span className="bubble"><ShieldTick size={28} color="currentColor" variant="Bold" /></span>
      BullPay
    </div>
  );
}

export function Badge({status}: {status: Status}) {
  return <span className={`badge ${STATUS[status].tone}`}>{STATUS[status].label}</span>;
}

export function PhoneField({value, onChange}: {value: string; onChange: (v: string) => void}) {
  return (
    <label className="field">
      Votre numéro Mobile Money
      <input type="tel" inputMode="tel" autoComplete="tel" value={value} onChange={e => onChange(e.target.value)} />
    </label>
  );
}

export interface Provider {rail: string; name: string; available: boolean}

/** Seuls les moyens réellement disponibles sur le serveur sont proposés. */
export function useRails() {
  const [rails, setRails] = useState<Provider[]>([]);
  const [rail, setRail] = useState('');
  useEffect(() => {
    fetch(`${API_BASE}/v1/providers`)
      .then(r => r.json())
      .then((d: {items: Provider[]; default: string}) => {
        setRails(d.items.filter(p => p.available));
        setRail(d.default);
      })
      .catch(() => {});
  }, []);
  return {rails, rail, setRail};
}

export function Rails({rails, rail, setRail}: ReturnType<typeof useRails>) {
  if (rails.length < 2) return null;
  return (
    <label className="field">
      Moyen de paiement
      <select value={rail} onChange={e => setRail(e.target.value)}>
        {rails.map(p => <option key={p.rail} value={p.rail}>{p.name}</option>)}
      </select>
    </label>
  );
}

const MESSAGE: Record<Status, string> = {
  PENDING: 'Ouvrez BullPay sur votre téléphone pour valider.',
  PROCESSING: 'Confirmez la demande sur votre téléphone. Ne payez pas une deuxième fois.',
  UNKNOWN: "La réponse de l'opérateur n'est pas encore arrivée. Ne payez pas une deuxième fois.",
  APPROVED: 'Paiement confirmé. Vous pouvez fermer cette page.',
  REJECTED: 'La demande a été refusée.',
  CANCELLED: 'La demande a été annulée par le vendeur.',
  EXPIRED: "Cette demande n'est plus valable.",
  FAILED: "Le paiement n'a pas abouti.",
};

/** État d'un paiement, relu sur le serveur jusqu'à un résultat définitif. */
export function PaymentStatus({initial}: {initial: Payment}) {
  const [payment, setPayment] = useState(initial);
  useEffect(() => {
    if (isFinal(payment.status)) return;
    const timer = setInterval(async () => {
      const res = await fetch(`${API_BASE}/v1/payments/requests/${encodeURIComponent(payment.id)}`).catch(() => null);
      if (res?.ok) setPayment((await res.json()) as Payment);
    }, 2500);
    return () => clearInterval(timer);
  }, [payment.id, payment.status]);

  return (
    <div className="stack center fade" aria-live="polite">
      <p className="who">{payment.merchant_name}</p>
      <p className="amount">{money(payment.amount_minor, payment.currency)}</p>
      <p className="muted">{payment.description}</p>
      <Badge status={payment.status} />
      <p>{MESSAGE[payment.status]}</p>
      {payment.status === 'PENDING' && <a className="btn" href={payment.deep_link}>Ouvrir BullPay</a>}
    </div>
  );
}
