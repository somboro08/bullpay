'use client';

import {ArrowRight, Clock, ShieldTick} from 'iconsax-react';
import {useParams} from 'next/navigation';
import {useEffect, useState} from 'react';

interface PaymentView {
  id: string;
  status: 'PENDING' | 'APPROVED' | 'REJECTED' | 'EXPIRED';
  amount_minor: number;
  currency: string;
  merchant_name: string;
  description: string;
  deep_link: string;
  require_digits_match: boolean;
  expires_at: string;
}

const API_BASE = process.env.NEXT_PUBLIC_API_URL ?? 'http://localhost:8080';

function formatCountdown(expiresAt: string, nowMs: number): string {
  const diff = Math.max(0, Math.floor((new Date(expiresAt).getTime() - nowMs) / 1000));
  const m = Math.floor(diff / 60);
  const s = diff % 60;
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

export default function PaymentFallbackPage() {
  const params = useParams<{id: string}>();
  const paymentId = params.id;
  const [payment, setPayment] = useState<PaymentView | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [nowMs, setNowMs] = useState<number>(Date.now());

  useEffect(() => {
    const tick = setInterval(() => setNowMs(Date.now()), 1000);
    return () => clearInterval(tick);
  }, []);

  useEffect(() => {
    if (!paymentId) return;
    let active = true;

    async function load() {
      try {
        const res = await fetch(`${API_BASE}/v1/payments/requests/${encodeURIComponent(paymentId)}`);
        if (!res.ok) throw new Error('Lien de paiement introuvable ou expiré.');
        const data = (await res.json()) as PaymentView;
        if (active) setPayment(data);
      } catch (e) {
        if (active) setError(e instanceof Error ? e.message : 'Erreur réseau');
      }
    }

    load();
    const timer = setInterval(load, 2500);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [paymentId]);

  if (error) {
    return (
      <main className="bp-page">
        <section className="bp-card">
          <div className="bp-head">
            <span className="bp-badge"><ShieldTick size={22} color="#FFC107" variant="Bold" /></span>
            <span className="bp-merchant">Bullpay</span>
          </div>
          <p className="bp-status ko">{error}</p>
        </section>
      </main>
    );
  }

  if (!payment) {
    return (
      <main className="bp-page">
        <section className="bp-card">
          <div className="bp-head">
            <span className="bp-badge"><ShieldTick size={22} color="#FFC107" variant="Bold" /></span>
            <span className="bp-merchant">Bullpay</span>
          </div>
          <p className="bp-desc">Chargement de la demande…</p>
        </section>
      </main>
    );
  }

  return (
    <main className="bp-page">
      <section className="bp-card">
        <div className="bp-head">
          <span className="bp-badge">
            <ShieldTick size={22} color="#FFC107" variant="Bold" />
          </span>
          <div>
            <p className="bp-merchant">{payment.merchant_name}</p>
            <p className="bp-desc">{payment.description}</p>
          </div>
        </div>

        <h1 className="bp-amount" style={{marginBottom: 14}}>
          {payment.amount_minor.toLocaleString('fr-FR')}
          <span className="bp-currency">{payment.currency}</span>
        </h1>

        {payment.status === 'PENDING' && (
          <div className="bp-timer-pill">
            <Clock size={14} color="#F5C13A" variant="Bold" />
            Expire dans {formatCountdown(payment.expires_at, nowMs)}
          </div>
        )}

        {payment.status === 'PENDING' ? (
          <>
            {payment.require_digits_match && (
              <p className="bp-hint" style={{marginTop: 0, marginBottom: 14, color: 'var(--bp-yellow-text)'}}>
                Vérification à 2 chiffres requise dans l’application Bullpay.
              </p>
            )}
            <a href={payment.deep_link} className="bp-btn-primary">
              Valider dans Bullpay
              <ArrowRight size={17} color="#0D0D0D" variant="Bold" />
            </a>
            <p className="bp-hint">
              Si le navigateur intégré de Facebook, Instagram ou TikTok bloque l’ouverture automatique, appuyez ci-dessus.
            </p>
          </>
        ) : (
          <p className={`bp-status ${payment.status === 'APPROVED' ? 'ok' : 'ko'}`}>
            {payment.status === 'APPROVED'
              ? 'Paiement confirmé.'
              : payment.status === 'REJECTED'
                ? 'Paiement refusé.'
                : 'Lien de paiement expiré.'}
          </p>
        )}
      </section>
    </main>
  );
}
