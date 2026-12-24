'use client';

import {
  AddCircle,
  Book1,
  Check,
  CloseCircle,
  Copy,
  ExportSquare,
  Key,
  Receipt21,
  Refresh,
  Send2,
  ShieldTick,
  Shop,
  TickCircle,
  Wallet3,
} from 'iconsax-react';
import Link from 'next/link';
import {useCallback, useEffect, useState} from 'react';

const API_BASE = process.env.NEXT_PUBLIC_API_URL ?? 'http://localhost:8080';

type PaymentStatus = 'PENDING' | 'APPROVED' | 'REJECTED' | 'EXPIRED';
type TabKey = 'transactions' | 'create' | 'merchants' | 'ledger';

interface PaymentRequest {
  id: string;
  status: PaymentStatus;
  amount_minor: number;
  fee_minor?: number;
  currency: string;
  merchant_id: string;
  merchant_name: string;
  merchant_ref: string;
  description: string;
  customer_ref?: string;
  confirm_digits?: string;
  auth_method?: string;
  reject_reason?: string;
  settlement_rail?: string;
  settlement_ref?: string;
  settled_at?: string;
  payment_url: string;
  deep_link: string;
  push_dispatched: boolean;
  expires_at: string;
  created_at: string;
  resolved_at?: string;
}

interface PaymentStats {
  total_count: number;
  pending_count: number;
  approved_count: number;
  rejected_count: number;
  expired_count: number;
  approved_volume_minor: number;
  fees_volume_minor: number;
  currency: string;
}

interface LedgerEntry {
  id: number;
  payment_request_id: string;
  account_id: string;
  direction: 'DEBIT' | 'CREDIT';
  amount_minor: number;
  currency: string;
  created_at: string;
}

interface WebhookDelivery {
  id: string;
  event_id: string;
  event_type: string;
  target_url: string;
  attempts: number;
  last_http_status?: number;
  delivered_at?: string;
  next_retry_at?: string;
  created_at: string;
}

interface MerchantSummary {
  id: string;
  name: string;
  api_key_prefix: string;
  default_webhook?: string;
  is_verified: boolean;
  created_at: string;
}

interface CreatedMerchant extends MerchantSummary {
  api_key: string;
  webhook_secret?: string;
}

const STATUS_LABELS: Record<PaymentStatus, string> = {
  PENDING: 'En attente',
  APPROVED: 'Approuvé',
  REJECTED: 'Refusé',
  EXPIRED: 'Expiré',
};

const RAIL_LABELS: Record<string, string> = {
  wallet: 'Wallet Bullpay',
  mtn_momo: 'MTN MoMo',
  moov_money: 'Moov Money',
  wave: 'Wave',
};

function fmtMoney(amount: number, currency = 'XOF'): string {
  return `${amount.toLocaleString('fr-FR')} ${currency}`;
}

function fmtDate(iso?: string): string {
  if (!iso) return '—';
  return new Date(iso).toLocaleString('fr-FR', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

export default function MerchantDashboardPage() {
  const [tab, setTab] = useState<TabKey>('transactions');
  const [apiKey, setApiKey] = useState('bp_test_demo_key_change_me');
  const [adminKey, setAdminKey] = useState('bp_admin_demo_key_change_me');
  const [livePolling, setLivePolling] = useState(true);
  const [health, setHealth] = useState<{storage?: string; queue?: string} | null>(null);
  const [errorBanner, setErrorBanner] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  // Transactions state
  const [stats, setStats] = useState<PaymentStats | null>(null);
  const [payments, setPayments] = useState<PaymentRequest[]>([]);
  const [statusFilter, setStatusFilter] = useState<string>('ALL');
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [detailPayment, setDetailPayment] = useState<PaymentRequest | null>(null);
  const [detailLedger, setDetailLedger] = useState<LedgerEntry[]>([]);
  const [actionBusy, setActionBusy] = useState(false);

  // Create form state
  const [amount, setAmount] = useState('12500');
  const [currency, setCurrency] = useState('XOF');
  const [customerRef, setCustomerRef] = useState('+2290102030405');
  const [settlementRail, setSettlementRail] = useState('wallet');
  const [description, setDescription] = useState('Sneakers Edition Nocturne');
  const [webhookUrl, setWebhookUrl] = useState('');
  const [requireDigits, setRequireDigits] = useState(true);
  const [rawResult, setRawResult] = useState('');
  const [createdPayment, setCreatedPayment] = useState<PaymentRequest | null>(null);
  const [submitting, setSubmitting] = useState(false);

  // Merchants state
  const [merchants, setMerchants] = useState<MerchantSummary[]>([]);
  const [newMerchantName, setNewMerchantName] = useState('');
  const [newMerchantWebhook, setNewMerchantWebhook] = useState('');
  const [newMerchantVerified, setNewMerchantVerified] = useState(true);
  const [lastIssuedCreds, setLastIssuedCreds] = useState<CreatedMerchant | null>(null);

  // Ledger & Webhooks state
  const [ledgerEntries, setLedgerEntries] = useState<LedgerEntry[]>([]);
  const [ledgerTotals, setLedgerTotals] = useState({debit: 0, credit: 0, balanced: true});
  const [webhookLogs, setWebhookLogs] = useState<WebhookDelivery[]>([]);

  const authHeaders = useCallback((): Record<string, string> => {
    const h: Record<string, string> = {};
    if (adminKey.trim()) h['X-Admin-Key'] = adminKey.trim();
    if (apiKey.trim()) h['X-API-Key'] = apiKey.trim();
    return h;
  }, [adminKey, apiKey]);

  const loadHealth = useCallback(async () => {
    try {
      const res = await fetch(`${API_BASE}/healthz`);
      if (res.ok) setHealth((await res.json()) as {storage?: string; queue?: string});
    } catch {
      setHealth(null);
    }
  }, []);

  const loadTransactions = useCallback(async () => {
    try {
      const qs = new URLSearchParams();
      if (statusFilter !== 'ALL') qs.set('status', statusFilter);
      if (searchQuery.trim()) qs.set('q', searchQuery.trim());
      qs.set('limit', '50');

      const [statsRes, listRes] = await Promise.all([
        fetch(`${API_BASE}/v1/payments/stats`, {headers: authHeaders()}),
        fetch(`${API_BASE}/v1/payments/requests?${qs.toString()}`, {headers: authHeaders()}),
      ]);
      if (!statsRes.ok || !listRes.ok) {
        setErrorBanner('Impossible de charger les transactions — vérifiez la clé API / Admin.');
        return;
      }
      setErrorBanner(null);
      setStats((await statsRes.json()) as PaymentStats);
      const listData = (await listRes.json()) as {items: PaymentRequest[]};
      setPayments(listData.items ?? []);
    } catch {
      setErrorBanner('API Bullpay injoignable sur ' + API_BASE);
    }
  }, [authHeaders, searchQuery, statusFilter]);

  const loadDetails = useCallback(
    async (id: string) => {
      try {
        const res = await fetch(`${API_BASE}/v1/payments/requests/${encodeURIComponent(id)}/details`, {
          headers: authHeaders(),
        });
        if (!res.ok) return;
        const data = (await res.json()) as {payment: PaymentRequest; ledger_entries: LedgerEntry[]};
        setDetailPayment(data.payment);
        setDetailLedger(data.ledger_entries ?? []);
      } catch {
        // Ignore transient polling error
      }
    },
    [authHeaders],
  );

  const loadMerchants = useCallback(async () => {
    try {
      const res = await fetch(`${API_BASE}/v1/merchants`, {headers: authHeaders()});
      if (!res.ok) return;
      const data = (await res.json()) as {items: MerchantSummary[]};
      setMerchants(data.items ?? []);
    } catch {
      // Ignore
    }
  }, [authHeaders]);

  const loadLedgerAndWebhooks = useCallback(async () => {
    try {
      const [ledRes, whRes] = await Promise.all([
        fetch(`${API_BASE}/v1/ledger/entries?limit=100`, {headers: authHeaders()}),
        fetch(`${API_BASE}/v1/webhooks/deliveries?limit=50`, {headers: authHeaders()}),
      ]);
      if (ledRes.ok) {
        const ledData = (await ledRes.json()) as {
          items: LedgerEntry[];
          debit_total: number;
          credit_total: number;
          balanced: boolean;
        };
        setLedgerEntries(ledData.items ?? []);
        setLedgerTotals({
          debit: ledData.debit_total ?? 0,
          credit: ledData.credit_total ?? 0,
          balanced: Boolean(ledData.balanced),
        });
      }
      if (whRes.ok) {
        const whData = (await whRes.json()) as {items: WebhookDelivery[]};
        setWebhookLogs(whData.items ?? []);
      }
    } catch {
      // Ignore
    }
  }, [authHeaders]);

  useEffect(() => {
    loadHealth();
    loadTransactions();
    loadMerchants();
    loadLedgerAndWebhooks();
  }, [loadHealth, loadTransactions, loadMerchants, loadLedgerAndWebhooks]);

  useEffect(() => {
    if (selectedId) loadDetails(selectedId);
  }, [selectedId, loadDetails]);

  useEffect(() => {
    if (!livePolling) return;
    const timer = setInterval(() => {
      if (tab === 'transactions') {
        loadTransactions();
        if (selectedId) loadDetails(selectedId);
      } else if (tab === 'ledger') {
        loadLedgerAndWebhooks();
      } else if (tab === 'merchants') {
        loadMerchants();
      }
    }, 3000);
    return () => clearInterval(timer);
  }, [livePolling, tab, selectedId, loadTransactions, loadDetails, loadLedgerAndWebhooks, loadMerchants]);

  async function copyText(label: string, value: string) {
    try {
      await navigator.clipboard.writeText(value);
      setCopiedKey(label);
      setTimeout(() => setCopiedKey(null), 1500);
    } catch {
      // Clipboard API unavailable
    }
  }

  async function createDemoPayment(e: React.FormEvent) {
    e.preventDefault();
    setSubmitting(true);
    setCreatedPayment(null);
    setRawResult('Création en cours…');

    try {
      const res = await fetch(`${API_BASE}/v1/payments/requests`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-API-Key': apiKey.trim(),
          'Idempotency-Key': `dash_${Date.now()}`,
        },
        body: JSON.stringify({
          amount_minor: Number(amount),
          currency,
          merchant_ref: `ord_${Date.now()}`,
          description,
          customer_ref: customerRef.trim(),
          settlement_rail: settlementRail,
          webhook_url: webhookUrl.trim(),
          require_digits_match: requireDigits,
        }),
      });
      const text = await res.text();
      setRawResult(text);
      if (res.ok) {
        const pr = JSON.parse(text) as PaymentRequest;
        setCreatedPayment(pr);
        setSelectedId(pr.id);
        loadTransactions();
      }
    } catch (err) {
      setRawResult(`Erreur réseau : ${String(err)}`);
    } finally {
      setSubmitting(false);
    }
  }

  async function simulateDecision(pr: PaymentRequest, approve: boolean) {
    setActionBusy(true);
    try {
      const path = approve ? 'confirm' : 'reject';
      const body = approve
        ? {digits: pr.confirm_digits ?? '', auth_method: 'biometric'}
        : {reason: 'dashboard_simulation'};
      const res = await fetch(`${API_BASE}/v1/payments/requests/${encodeURIComponent(pr.id)}/${path}`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify(body),
      });
      if (res.ok) {
        await Promise.all([loadTransactions(), loadDetails(pr.id), loadLedgerAndWebhooks()]);
      }
    } finally {
      setActionBusy(false);
    }
  }

  async function handleCreateMerchant(e: React.FormEvent) {
    e.preventDefault();
    if (!newMerchantName.trim()) return;
    try {
      const res = await fetch(`${API_BASE}/v1/merchants`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-Admin-Key': adminKey.trim(),
        },
        body: JSON.stringify({
          name: newMerchantName.trim(),
          default_webhook: newMerchantWebhook.trim(),
          is_verified: newMerchantVerified,
        }),
      });
      if (res.ok) {
        const created = (await res.json()) as CreatedMerchant;
        setLastIssuedCreds(created);
        setNewMerchantName('');
        setNewMerchantWebhook('');
        loadMerchants();
      } else {
        setErrorBanner('Création marchand refusée — vérifiez la clé Admin.');
      }
    } catch {
      setErrorBanner('Erreur réseau lors de la création du marchand.');
    }
  }

  async function handleRotateKey(merchantId: string) {
    try {
      const res = await fetch(`${API_BASE}/v1/merchants/${encodeURIComponent(merchantId)}/rotate-key`, {
        method: 'POST',
        headers: authHeaders(),
      });
      if (res.ok) {
        const rotated = (await res.json()) as CreatedMerchant;
        setLastIssuedCreds(rotated);
        loadMerchants();
      }
    } catch {
      setErrorBanner('Rotation de clé impossible.');
    }
  }

  return (
    <main className="bp-dash">
      <header className="bp-dash-header">
        <Link href="/" className="bp-brand">
          <span className="bp-badge" style={{width: 38, height: 38}}>
            <Wallet3 size={20} color="#FFC107" variant="Bold" />
          </span>
          Bullpay Console
        </Link>

        <div className="bp-header-meta">
          <span className="bp-env-pill">
            <span className="bp-dot-live" />
            DB: {health?.storage ?? 'hors ligne'}
          </span>
          <span className="bp-env-pill">Queue: {health?.queue ?? '—'}</span>
          <button
            type="button"
            className="bp-filter-btn"
            onClick={() => setLivePolling(v => !v)}
            title="Activer ou couper le rafraîchissement temps réel"
          >
            {livePolling ? 'Temps réel : ON' : 'Temps réel : OFF'}
          </button>
        </div>
      </header>

      <div className="bp-auth-bar">
        <div className="bp-field">
          <label htmlFor="global-api-key">Clé API marchand (X-API-Key)</label>
          <input
            id="global-api-key"
            className="bp-input mono"
            value={apiKey}
            onChange={e => setApiKey(e.target.value)}
            placeholder="bp_test_…"
          />
        </div>
        <div className="bp-field">
          <label htmlFor="global-admin-key">Clé Admin opérations (X-Admin-Key)</label>
          <input
            id="global-admin-key"
            className="bp-input mono"
            value={adminKey}
            onChange={e => setAdminKey(e.target.value)}
            placeholder="Laisser vide pour vue marchand uniquement"
          />
        </div>
      </div>

      {errorBanner && (
        <p className="bp-status ko" style={{marginTop: 14, textAlign: 'left'}}>
          {errorBanner}
        </p>
      )}

      <nav className="bp-tabs" aria-label="Sections du dashboard">
        <button
          type="button"
          className={`bp-tab ${tab === 'transactions' ? 'active' : ''}`}
          onClick={() => setTab('transactions')}
        >
          <Receipt21 size={17} color={tab === 'transactions' ? '#FFC107' : '#A1A1A6'} variant="Bold" />
          Transactions
        </button>
        <button
          type="button"
          className={`bp-tab ${tab === 'create' ? 'active' : ''}`}
          onClick={() => setTab('create')}
        >
          <AddCircle size={17} color={tab === 'create' ? '#FFC107' : '#A1A1A6'} variant="Bold" />
          Nouvelle demande
        </button>
        <button
          type="button"
          className={`bp-tab ${tab === 'merchants' ? 'active' : ''}`}
          onClick={() => setTab('merchants')}
        >
          <Shop size={17} color={tab === 'merchants' ? '#FFC107' : '#A1A1A6'} variant="Bold" />
          Marchands &amp; Clés
        </button>
        <button
          type="button"
          className={`bp-tab ${tab === 'ledger' ? 'active' : ''}`}
          onClick={() => setTab('ledger')}
        >
          <Book1 size={17} color={tab === 'ledger' ? '#FFC107' : '#A1A1A6'} variant="Bold" />
          Grand livre &amp; Webhooks
        </button>
      </nav>

      {/* TAB 1: TRANSACTIONS + LIVE DETAIL */}
      {tab === 'transactions' && (
        <section>
          <div className="bp-kpi-grid">
            <div className="bp-kpi">
              <span className="bp-kpi-label">Volume approuvé</span>
              <span className="bp-kpi-value">{fmtMoney(stats?.approved_volume_minor ?? 0, stats?.currency ?? 'XOF')}</span>
              <span className="bp-kpi-sub">Frais plateforme : {fmtMoney(stats?.fees_volume_minor ?? 0, stats?.currency ?? 'XOF')}</span>
            </div>
            <div className="bp-kpi">
              <span className="bp-kpi-label">En attente</span>
              <span className="bp-kpi-value" style={{color: 'var(--bp-yellow)'}}>{stats?.pending_count ?? 0}</span>
              <span className="bp-kpi-sub">Sessions actives</span>
            </div>
            <div className="bp-kpi">
              <span className="bp-kpi-label">Approuvées</span>
              <span className="bp-kpi-value" style={{color: 'var(--bp-success)'}}>{stats?.approved_count ?? 0}</span>
              <span className="bp-kpi-sub">Écritures ledger créées</span>
            </div>
            <div className="bp-kpi">
              <span className="bp-kpi-label">Refusées / Expirées</span>
              <span className="bp-kpi-value" style={{color: 'var(--bp-danger)'}}>
                {(stats?.rejected_count ?? 0) + (stats?.expired_count ?? 0)}
              </span>
              <span className="bp-kpi-sub">Total requêtes : {stats?.total_count ?? 0}</span>
            </div>
          </div>

          <div className="bp-split-grid">
            <div className="bp-panel">
              <div className="bp-panel-title">
                <span>Transactions récentes</span>
                <button type="button" className="bp-btn-secondary bp-btn-sm" onClick={loadTransactions}>
                  <Refresh size={14} color="#FFFFFF" variant="Bold" />
                  Actualiser
                </button>
              </div>

              <div className="bp-toolbar">
                <input
                  className="bp-input"
                  style={{maxWidth: 260}}
                  value={searchQuery}
                  onChange={e => setSearchQuery(e.target.value)}
                  placeholder="Rechercher ID, réf, client…"
                />
                <div className="bp-filter-row">
                  {['ALL', 'PENDING', 'APPROVED', 'REJECTED', 'EXPIRED'].map(st => (
                    <button
                      key={st}
                      type="button"
                      className={`bp-filter-btn ${statusFilter === st ? 'active' : ''}`}
                      onClick={() => setStatusFilter(st)}
                    >
                      {st === 'ALL' ? 'Tout' : STATUS_LABELS[st as PaymentStatus]}
                    </button>
                  ))}
                </div>
              </div>

              {payments.length === 0 ? (
                <div className="bp-empty">
                  Aucune transaction pour le moment. Créez une demande dans l’onglet « Nouvelle demande ».
                </div>
              ) : (
                <div className="bp-table-wrap">
                  <table className="bp-table">
                    <thead>
                      <tr>
                        <th>ID / Réf</th>
                        <th>Client</th>
                        <th>Montant</th>
                        <th>Statut</th>
                        <th>Créé</th>
                      </tr>
                    </thead>
                    <tbody>
                      {payments.map(pr => (
                        <tr
                          key={pr.id}
                          className={`clickable ${selectedId === pr.id ? 'selected' : ''}`}
                          onClick={() => setSelectedId(pr.id)}
                        >
                          <td>
                            <div className="bp-mono" style={{color: 'var(--bp-text)', fontWeight: 600}}>{pr.id}</div>
                            <div style={{fontSize: 11.5, color: 'var(--bp-text-muted)'}}>{pr.merchant_ref}</div>
                          </td>
                          <td className="bp-mono">{pr.customer_ref || '—'}</td>
                          <td className="bp-mono" style={{color: 'var(--bp-text)', fontWeight: 700}}>
                            {fmtMoney(pr.amount_minor, pr.currency)}
                          </td>
                          <td>
                            <span className={`bp-chip ${pr.status}`}>{STATUS_LABELS[pr.status]}</span>
                          </td>
                          <td style={{fontSize: 12}}>{fmtDate(pr.created_at)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>

            <aside className="bp-panel">
              <div className="bp-panel-title">
                <span>Détail en temps réel</span>
                {detailPayment && <span className={`bp-chip ${detailPayment.status}`}>{STATUS_LABELS[detailPayment.status]}</span>}
              </div>

              {!detailPayment ? (
                <div className="bp-empty">Sélectionnez une transaction pour inspecter ses écritures et son statut.</div>
              ) : (
                <>
                  <div>
                    <div className="bp-amount" style={{fontSize: 30}}>
                      {detailPayment.amount_minor.toLocaleString('fr-FR')}
                      <span className="bp-currency">{detailPayment.currency}</span>
                    </div>
                    <p className="bp-desc">{detailPayment.description}</p>
                  </div>

                  {detailPayment.confirm_digits && detailPayment.status === 'PENDING' && (
                    <div className="bp-digits-badge">
                      <span>Code à 2 chiffres :</span>
                      <span className="bp-digits-value">{detailPayment.confirm_digits}</span>
                    </div>
                  )}

                  <div>
                    <div className="bp-kv"><span>ID</span><span className="bp-mono">{detailPayment.id}</span></div>
                    <div className="bp-kv"><span>Marchand</span><span>{detailPayment.merchant_name}</span></div>
                    <div className="bp-kv"><span>Client</span><span className="bp-mono">{detailPayment.customer_ref || '—'}</span></div>
                    <div className="bp-kv"><span>Push envoyé</span><span>{detailPayment.push_dispatched ? 'Oui' : 'Non'}</span></div>
                    <div className="bp-kv"><span>Méthode auth</span><span>{detailPayment.auth_method || '—'}</span></div>
                    <div className="bp-kv"><span>Rail règlement</span><span>{RAIL_LABELS[detailPayment.settlement_rail ?? 'wallet'] ?? detailPayment.settlement_rail ?? 'Wallet Bullpay'}</span></div>
                    <div className="bp-kv"><span>Réf. règlement</span><span className="bp-mono" style={{fontSize: 11.5}}>{detailPayment.settlement_ref || '—'}</span></div>
                    <div className="bp-kv"><span>Expiration</span><span>{fmtDate(detailPayment.expires_at)}</span></div>
                  </div>

                  {detailPayment.status === 'PENDING' && (
                    <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10}}>
                      <button
                        type="button"
                        className="bp-btn-primary"
                        disabled={actionBusy}
                        onClick={() => simulateDecision(detailPayment, true)}
                      >
                        <TickCircle size={16} color="#0D0D0D" variant="Bold" />
                        Approuver
                      </button>
                      <button
                        type="button"
                        className="bp-btn-danger"
                        disabled={actionBusy}
                        onClick={() => simulateDecision(detailPayment, false)}
                      >
                        <CloseCircle size={16} color="#F06A78" variant="Bold" />
                        Refuser
                      </button>
                    </div>
                  )}

                  <a className="bp-btn-secondary" href={detailPayment.payment_url} target="_blank" rel="noreferrer">
                    <ExportSquare size={15} color="#FFFFFF" variant="Bold" />
                    Ouvrir le lien fallback
                  </a>

                  {detailLedger.length > 0 && (
                    <div>
                      <div className="bp-kpi-label" style={{marginBottom: 8}}>Écritures comptables (double-entry)</div>
                      {detailLedger.map(e => (
                        <div key={e.id} className="bp-kv">
                          <span className="bp-mono" style={{fontSize: 11.5}}>{e.account_id}</span>
                          <span style={{display: 'inline-flex', alignItems: 'center', gap: 6}}>
                            <span className={`bp-chip ${e.direction}`}>{e.direction}</span>
                            <span className="bp-mono">{fmtMoney(e.amount_minor, e.currency)}</span>
                          </span>
                        </div>
                      ))}
                    </div>
                  )}
                </>
              )}
            </aside>
          </div>
        </section>
      )}

      {/* TAB 2: CREATE PAYMENT */}
      {tab === 'create' && (
        <section>
          <h1 className="bp-dash-title">Déclencher une demande Push-to-Pay</h1>
          <p className="bp-dash-sub">
            En production, ne jamais exposer <code>X-API-Key</code> côté navigateur : appelez l’API Bullpay depuis votre serveur ou via <code>@bullpay/pay-js</code>.
          </p>

          <div className="bp-dash-grid">
            <form className="bp-panel" onSubmit={createDemoPayment}>
              <div style={{display: 'grid', gridTemplateColumns: '1fr 120px', gap: 12}}>
                <div className="bp-field">
                  <label htmlFor="dash-amount">Montant (entier)</label>
                  <input
                    id="dash-amount"
                    className="bp-input mono"
                    value={amount}
                    onChange={e => setAmount(e.target.value)}
                    type="number"
                    min="100"
                  />
                </div>
                <div className="bp-field">
                  <label htmlFor="dash-cur">Devise</label>
                  <select id="dash-cur" className="bp-select mono" value={currency} onChange={e => setCurrency(e.target.value)}>
                    <option value="XOF">XOF</option>
                    <option value="EUR">EUR</option>
                    <option value="USD">USD</option>
                  </select>
                </div>
              </div>

              <div className="bp-field">
                <label htmlFor="dash-ref">Identifiant / numéro client</label>
                <input
                  id="dash-ref"
                  className="bp-input mono"
                  value={customerRef}
                  onChange={e => setCustomerRef(e.target.value)}
                />
              </div>

              <div className="bp-field">
                <label htmlFor="dash-rail">Rail de règlement</label>
                <select
                  id="dash-rail"
                  className="bp-select"
                  value={settlementRail}
                  onChange={e => setSettlementRail(e.target.value)}
                >
                  <option value="wallet">Wallet Bullpay</option>
                  <option value="mtn_momo">MTN MoMo</option>
                  <option value="moov_money">Moov Money</option>
                  <option value="wave">Wave</option>
                </select>
              </div>

              <div className="bp-field">
                <label htmlFor="dash-desc">Description</label>
                <input id="dash-desc" className="bp-input" value={description} onChange={e => setDescription(e.target.value)} />
              </div>

              <div className="bp-field">
                <label htmlFor="dash-wh">URL webhook (optionnel)</label>
                <input
                  id="dash-wh"
                  className="bp-input mono"
                  value={webhookUrl}
                  onChange={e => setWebhookUrl(e.target.value)}
                  placeholder="https://marchand.exemple/webhooks/bullpay"
                />
              </div>

              <label style={{display: 'flex', gap: 10, alignItems: 'center', fontSize: 13.5, color: 'var(--bp-text-secondary)', cursor: 'pointer'}}>
                <input
                  type="checkbox"
                  checked={requireDigits}
                  onChange={e => setRequireDigits(e.target.checked)}
                  style={{accentColor: '#FFC107'}}
                />
                Exiger la confirmation à 2 chiffres (façon GitHub)
              </label>

              <button type="submit" className="bp-btn-primary" disabled={submitting}>
                <Send2 size={17} color="#0D0D0D" variant="Bold" />
                {submitting ? 'Envoi…' : 'Envoyer la demande'}
              </button>
            </form>

            <section className="bp-panel">
              {createdPayment?.confirm_digits && (
                <div className="bp-digits-badge">
                  <span>Code à afficher au client :</span>
                  <span className="bp-digits-value">{createdPayment.confirm_digits}</span>
                </div>
              )}

              <div className="bp-field" style={{flex: 1, display: 'flex', flexDirection: 'column'}}>
                <label>Réponse JSON de l’API</label>
                <pre className="bp-code-box">{rawResult || 'Aucune requête envoyée pour le moment.'}</pre>
              </div>

              {createdPayment?.payment_url && (
                <div style={{display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10}}>
                  <a className="bp-btn-secondary" href={createdPayment.payment_url} target="_blank" rel="noreferrer">
                    <ExportSquare size={15} color="#FFFFFF" variant="Bold" />
                    Lien fallback
                  </a>
                  <button type="button" className="bp-btn-secondary" onClick={() => setTab('transactions')}>
                    Voir le détail live
                  </button>
                </div>
              )}
            </section>
          </div>
        </section>
      )}

      {/* TAB 3: MERCHANTS & API KEYS */}
      {tab === 'merchants' && (
        <section className="bp-split-grid">
          <div className="bp-panel">
            <div className="bp-panel-title">
              <span>Marchands enregistrés</span>
              <button type="button" className="bp-btn-secondary bp-btn-sm" onClick={loadMerchants}>
                <Refresh size={14} color="#FFFFFF" variant="Bold" />
                Actualiser
              </button>
            </div>

            {lastIssuedCreds && (
              <div className="bp-secret-box">
                <div style={{display: 'flex', alignItems: 'center', gap: 6, color: 'var(--bp-yellow)', fontWeight: 700}}>
                  <Key size={16} color="#FFC107" variant="Bold" />
                  Clés générées pour {lastIssuedCreds.name} (affichées une seule fois)
                </div>
                <div className="bp-kv">
                  <span>API Key</span>
                  <button
                    type="button"
                    className="bp-filter-btn bp-mono"
                    onClick={() => copyText('apikey', lastIssuedCreds.api_key)}
                  >
                    {lastIssuedCreds.api_key} {copiedKey === 'apikey' ? <Check size={13} color="#3DD68C" /> : <Copy size={13} color="#FFC107" />}
                  </button>
                </div>
                {lastIssuedCreds.webhook_secret && (
                  <div className="bp-kv">
                    <span>Webhook Secret</span>
                    <button
                      type="button"
                      className="bp-filter-btn bp-mono"
                      onClick={() => copyText('whsec', lastIssuedCreds.webhook_secret ?? '')}
                    >
                      {lastIssuedCreds.webhook_secret} {copiedKey === 'whsec' ? <Check size={13} color="#3DD68C" /> : <Copy size={13} color="#FFC107" />}
                    </button>
                  </div>
                )}
              </div>
            )}

            {merchants.length === 0 ? (
              <div className="bp-empty">Aucun marchand visible. Renseignez une clé API ou Admin valide.</div>
            ) : (
              <div className="bp-table-wrap">
                <table className="bp-table">
                  <thead>
                    <tr>
                      <th>Marchand</th>
                      <th>Préfixe clé</th>
                      <th>Webhook défaut</th>
                      <th>Action</th>
                    </tr>
                  </thead>
                  <tbody>
                    {merchants.map(m => (
                      <tr key={m.id}>
                        <td>
                          <div style={{display: 'flex', alignItems: 'center', gap: 6, color: 'var(--bp-text)', fontWeight: 700}}>
                            {m.name}
                            {m.is_verified && <ShieldTick size={15} color="#FFC107" variant="Bold" />}
                          </div>
                          <div className="bp-mono" style={{fontSize: 11.5}}>{m.id}</div>
                        </td>
                        <td className="bp-mono">{m.api_key_prefix}</td>
                        <td className="bp-mono" style={{fontSize: 11.5}}>{m.default_webhook || '—'}</td>
                        <td>
                          <button type="button" className="bp-btn-secondary bp-btn-sm" onClick={() => handleRotateKey(m.id)}>
                            <Key size={13} color="#FFC107" variant="Bold" />
                            Rotation clé
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          <form className="bp-panel" onSubmit={handleCreateMerchant}>
            <div className="bp-panel-title">Nouveau marchand</div>
            <div className="bp-field">
              <label htmlFor="mrc-name">Nom commercial</label>
              <input
                id="mrc-name"
                className="bp-input"
                value={newMerchantName}
                onChange={e => setNewMerchantName(e.target.value)}
                placeholder="Ex. Librairie du Port"
                required
              />
            </div>
            <div className="bp-field">
              <label htmlFor="mrc-wh">Webhook par défaut (optionnel)</label>
              <input
                id="mrc-wh"
                className="bp-input mono"
                value={newMerchantWebhook}
                onChange={e => setNewMerchantWebhook(e.target.value)}
                placeholder="https://…"
              />
            </div>
            <label style={{display: 'flex', gap: 10, alignItems: 'center', fontSize: 13.5, color: 'var(--bp-text-secondary)', cursor: 'pointer'}}>
              <input
                type="checkbox"
                checked={newMerchantVerified}
                onChange={e => setNewMerchantVerified(e.target.checked)}
                style={{accentColor: '#FFC107'}}
              />
              Badge marchand vérifié
            </label>
            <button type="submit" className="bp-btn-primary">
              <AddCircle size={17} color="#0D0D0D" variant="Bold" />
              Créer le marchand
            </button>
            <p className="bp-hint" style={{marginTop: 0}}>
              Requiert <code>X-Admin-Key</code>. Les clés sont stockées hachées (SHA-256) côté serveur.
            </p>
          </form>
        </section>
      )}

      {/* TAB 4: DOUBLE-ENTRY LEDGER & WEBHOOKS */}
      {tab === 'ledger' && (
        <section style={{display: 'flex', flexDirection: 'column', gap: 20}}>
          <div className={`bp-balance-bar ${ledgerTotals.balanced ? '' : 'unbalanced'}`}>
            <span>
              {ledgerTotals.balanced
                ? 'Grand livre équilibré (Somme Débits = Somme Crédits)'
                : 'Alerte : déséquilibre comptable détecté'}
            </span>
            <span className="bp-mono">
              DEBIT {ledgerTotals.debit.toLocaleString('fr-FR')} · CREDIT {ledgerTotals.credit.toLocaleString('fr-FR')}
            </span>
          </div>

          <div className="bp-split-grid">
            <div className="bp-panel">
              <div className="bp-panel-title">
                <span>Écritures comptables (ledger_entries)</span>
                <button type="button" className="bp-btn-secondary bp-btn-sm" onClick={loadLedgerAndWebhooks}>
                  <Refresh size={14} color="#FFFFFF" variant="Bold" />
                  Actualiser
                </button>
              </div>
              {ledgerEntries.length === 0 ? (
                <div className="bp-empty">Aucune écriture comptable pour le moment. Approuvez un paiement pour générer les lignes DEBIT/CREDIT.</div>
              ) : (
                <div className="bp-table-wrap">
                  <table className="bp-table">
                    <thead>
                      <tr>
                        <th>Paiement</th>
                        <th>Compte</th>
                        <th>Sens</th>
                        <th>Montant</th>
                      </tr>
                    </thead>
                    <tbody>
                      {ledgerEntries.map(e => (
                        <tr key={e.id}>
                          <td className="bp-mono" style={{fontSize: 12}}>{e.payment_request_id}</td>
                          <td className="bp-mono" style={{fontSize: 12, color: 'var(--bp-text)'}}>{e.account_id}</td>
                          <td><span className={`bp-chip ${e.direction}`}>{e.direction}</span></td>
                          <td className="bp-mono" style={{fontWeight: 700}}>{fmtMoney(e.amount_minor, e.currency)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>

            <div className="bp-panel">
              <div className="bp-panel-title">Livraisons Webhook</div>
              {webhookLogs.length === 0 ? (
                <div className="bp-empty">Aucune tentative webhook enregistrée. Renseignez une URL webhook lors de la création d’une demande.</div>
              ) : (
                <div style={{display: 'flex', flexDirection: 'column', gap: 10}}>
                  {webhookLogs.map(w => (
                    <div key={w.id} style={{background: 'var(--bp-surface)', borderRadius: 14, padding: 12, fontSize: 12}}>
                      <div style={{display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4}}>
                        <span className="bp-mono" style={{color: 'var(--bp-text)', fontWeight: 700}}>{w.event_type}</span>
                        <span className={`bp-chip ${w.delivered_at ? 'APPROVED' : 'PENDING'}`}>
                          {w.delivered_at ? `HTTP ${w.last_http_status ?? 200}` : `Essai #${w.attempts}`}
                        </span>
                      </div>
                      <div className="bp-mono" style={{color: 'var(--bp-text-muted)', wordBreak: 'break-all'}}>{w.target_url}</div>
                      <div style={{color: 'var(--bp-text-dim)', marginTop: 4}}>{fmtDate(w.created_at)}</div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </section>
      )}
    </main>
  );
}
