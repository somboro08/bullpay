'use client';

import {ExportSquare, Send2, ShieldTick, Wallet3} from 'iconsax-react';
import {useState} from 'react';

const API_BASE = process.env.NEXT_PUBLIC_API_URL ?? 'http://localhost:8080';

interface ApiResult {
  id?: string;
  confirm_digits?: string;
  payment_url?: string;
  status?: string;
}

export default function MerchantDashboardPage() {
  const [apiKey, setApiKey] = useState('bp_test_demo_key_change_me');
  const [amount, setAmount] = useState('12500');
  const [customerRef, setCustomerRef] = useState('+2290102030405');
  const [description, setDescription] = useState('Sneakers Edition Nocturne');
  const [requireDigits, setRequireDigits] = useState(true);
  const [rawResult, setRawResult] = useState('');
  const [parsed, setParsed] = useState<ApiResult | null>(null);
  const [submitting, setSubmitting] = useState(false);

  async function createDemoPayment(e: React.FormEvent) {
    e.preventDefault();
    setSubmitting(true);
    setParsed(null);
    setRawResult('Création en cours…');

    try {
      const res = await fetch(`${API_BASE}/v1/payments/requests`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-API-Key': apiKey,
          'Idempotency-Key': `dash_${Date.now()}`,
        },
        body: JSON.stringify({
          amount_minor: Number(amount),
          currency: 'XOF',
          merchant_ref: `ord_${Date.now()}`,
          description,
          customer_ref: customerRef,
          require_digits_match: requireDigits,
        }),
      });
      const text = await res.text();
      setRawResult(text);
      if (res.ok) setParsed(JSON.parse(text) as ApiResult);
    } catch (err) {
      setRawResult(`Erreur réseau : ${String(err)}`);
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <main className="bp-dash">
      <header className="bp-dash-header">
        <span className="bp-brand">
          <span className="bp-badge" style={{width: 36, height: 36}}>
            <Wallet3 size={19} color="#FFC107" variant="Bold" />
          </span>
          Bullpay
        </span>
        <span style={{display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12.5, color: 'var(--bp-text-muted)'}}>
          <ShieldTick size={16} color="#FFC107" variant="Bold" />
          Environnement local
        </span>
      </header>

      <h1 className="bp-dash-title">Déclencher une demande Push-to-Pay</h1>
      <p className="bp-dash-sub">
        En production, ne jamais exposer <code>X-API-Key</code> côté navigateur : appelez l’API Bullpay depuis votre serveur ou votre SDK backend.
      </p>

      <div className="bp-dash-grid">
        <form className="bp-panel" onSubmit={createDemoPayment}>
          <div className="bp-field">
            <label htmlFor="dash-key">Clé API marchand</label>
            <input id="dash-key" className="bp-input mono" value={apiKey} onChange={e => setApiKey(e.target.value)} />
          </div>

          <div className="bp-field">
            <label htmlFor="dash-amount">Montant (XOF, entier)</label>
            <input id="dash-amount" className="bp-input mono" value={amount} onChange={e => setAmount(e.target.value)} type="number" min="100" />
          </div>

          <div className="bp-field">
            <label htmlFor="dash-ref">Identifiant / numéro client</label>
            <input id="dash-ref" className="bp-input mono" value={customerRef} onChange={e => setCustomerRef(e.target.value)} />
          </div>

          <div className="bp-field">
            <label htmlFor="dash-desc">Description</label>
            <input id="dash-desc" className="bp-input" value={description} onChange={e => setDescription(e.target.value)} />
          </div>

          <label style={{display: 'flex', gap: 10, alignItems: 'center', fontSize: 13.5, color: 'var(--bp-text-secondary)', cursor: 'pointer'}}>
            <input type="checkbox" checked={requireDigits} onChange={e => setRequireDigits(e.target.checked)} style={{accentColor: '#FFC107'}} />
            Exiger la confirmation à 2 chiffres
          </label>

          <button type="submit" className="bp-btn-primary" disabled={submitting}>
            <Send2 size={17} color="#0D0D0D" variant="Bold" />
            {submitting ? 'Envoi…' : 'Envoyer la demande'}
          </button>
        </form>

        <section className="bp-panel">
          {parsed?.confirm_digits && (
            <div className="bp-digits-badge">
              <span>Code à afficher au client :</span>
              <span className="bp-digits-value">{parsed.confirm_digits}</span>
            </div>
          )}

          <div className="bp-field" style={{flex: 1, display: 'flex', flexDirection: 'column'}}>
            <label>Réponse JSON de l’API</label>
            <pre className="bp-code-box">
              {rawResult || 'Aucune requête envoyée pour le moment.'}
            </pre>
          </div>

          {parsed?.payment_url && (
            <a className="bp-btn-secondary" href={parsed.payment_url}>
              <ExportSquare size={16} color="#FFFFFF" variant="Bold" />
              Ouvrir le lien fallback
            </a>
          )}
        </section>
      </div>
    </main>
  );
}
