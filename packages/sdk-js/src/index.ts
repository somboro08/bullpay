export type PaymentStatus =
  | 'PENDING' | 'PROCESSING' | 'UNKNOWN' | 'APPROVED'
  | 'REJECTED' | 'CANCELLED' | 'EXPIRED' | 'FAILED';

/** Un statut final ne changera plus. PROCESSING et UNKNOWN ne sont PAS des échecs. */
export const FINAL_STATUSES: readonly PaymentStatus[] = ['APPROVED', 'REJECTED', 'CANCELLED', 'EXPIRED', 'FAILED'];
export const isFinal = (status: PaymentStatus) => FINAL_STATUSES.includes(status);

export interface CreatePaymentRequestInput {
  amount_minor: number;
  currency: string;
  merchant_ref: string;
  description: string;
  customer_ref?: string;
  settlement_rail?: string;
  webhook_url?: string;
  require_digits_match?: boolean;
  expires_in_seconds?: number;
  idempotency_key?: string;
}

export interface PublicPaymentView {
  id: string;
  status: PaymentStatus;
  amount_minor: number;
  currency: string;
  merchant_name: string;
  description: string;
  deep_link: string;
  require_digits_match: boolean;
  expires_at: string;
}

export interface PaymentRequest extends PublicPaymentView {
  merchant_id: string;
  merchant_ref: string;
  customer_ref?: string;
  confirm_digits?: string;
  settlement_rail?: string;
  payment_url: string;
  created_at: string;
  resolved_at?: string;
}

export interface PaymentStats {
  total_count: number;
  pending_count: number;
  approved_count: number;
  rejected_count: number;
  expired_count: number;
  approved_volume_minor: number;
  fees_volume_minor: number;
  currency: string;
}

export interface PaymentLink {
  code: string;
  title: string;
  description: string;
  amount_minor: number;
  currency: string;
  max_uses: number;
  uses: number;
  disabled: boolean;
  expires_at?: string;
  url: string;
}

export class BullpayError extends Error {
  constructor(readonly status: number, readonly code: string, message: string) {
    super(message);
    this.name = 'BullpayError';
  }
}

export interface BullpayOptions {
  baseUrl: string;
  /** Côté serveur UNIQUEMENT. Ne jamais exposer dans le navigateur ou le mobile. */
  apiKey?: string;
}

export class BullpayClient {
  private readonly baseUrl: string;
  private readonly apiKey?: string;

  constructor(options: BullpayOptions) {
    this.baseUrl = options.baseUrl.replace(/\/+$/, '');
    this.apiKey = options.apiKey;
  }

  private async call<T>(path: string, init: {method?: string; body?: unknown; key?: boolean; headers?: Record<string, string>} = {}): Promise<T> {
    const headers: Record<string, string> = {...init.headers};
    if (init.body !== undefined) headers['Content-Type'] = 'application/json';
    if (init.key) {
      if (!this.apiKey) throw new Error('apiKey requis (usage serveur uniquement).');
      headers['X-API-Key'] = this.apiKey;
    }
    const res = await fetch(this.baseUrl + path, {
      method: init.method ?? 'GET',
      headers,
      body: init.body === undefined ? undefined : JSON.stringify(init.body),
    });
    const data = (await res.json().catch(() => ({}))) as {error?: string; code?: string};
    if (!res.ok) throw new BullpayError(res.status, data.code ?? 'unknown', data.error ?? `HTTP ${res.status}`);
    return data as T;
  }

  createPaymentRequest({idempotency_key, ...input}: CreatePaymentRequestInput): Promise<PaymentRequest> {
    return this.call('/v1/payments/requests', {
      method: 'POST', body: input, key: true,
      headers: idempotency_key ? {'Idempotency-Key': idempotency_key} : {},
    });
  }

  listPayments(params: {status?: PaymentStatus; q?: string; limit?: number; offset?: number} = {}): Promise<{items: PaymentRequest[]; total: number}> {
    const qs = new URLSearchParams();
    for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== '') qs.set(k, String(v));
    return this.call(`/v1/payments/requests?${qs.toString()}`, {key: true});
  }

  cancelPayment(id: string): Promise<PaymentRequest> {
    return this.call(`/v1/payments/requests/${encodeURIComponent(id)}/cancel`, {method: 'POST', key: true});
  }

  getStats(): Promise<PaymentStats> {
    return this.call('/v1/payments/stats', {key: true});
  }

  createLink(input: {title: string; description?: string; amount_minor: number; currency: string; max_uses?: number; expires_at?: string}): Promise<PaymentLink> {
    return this.call('/v1/links', {method: 'POST', body: input, key: true});
  }

  getPublicPayment(id: string): Promise<PublicPaymentView> {
    return this.call(`/v1/payments/requests/${encodeURIComponent(id)}`);
  }

  /** Surveille un paiement jusqu'à un statut final. Le webhook reste la preuve côté serveur. */
  async waitForResolution(id: string, opts: {intervalMs?: number; timeoutMs?: number; signal?: AbortSignal} = {}): Promise<PublicPaymentView> {
    const deadline = Date.now() + (opts.timeoutMs ?? 5 * 60 * 1000);
    while (Date.now() < deadline) {
      if (opts.signal?.aborted) throw new Error('Suivi annulé.');
      const view = await this.getPublicPayment(id);
      if (isFinal(view.status)) return view;
      await new Promise(resolve => setTimeout(resolve, opts.intervalMs ?? 2000));
    }
    throw new Error('Délai dépassé : le résultat n’est pas encore connu.');
  }

  /** Lien intent:// Android, utile dans les navigateurs intégrés aux réseaux sociaux. */
  buildAndroidIntentUrl(paymentId: string, fallbackWebUrl: string, packageName = 'com.bullpay'): string {
    return `intent://pay/${encodeURIComponent(paymentId)}#Intent;scheme=bullpay;package=${packageName};S.browser_fallback_url=${encodeURIComponent(fallbackWebUrl)};end`;
  }
}

/** Vérifie l'en-tête X-Bullpay-Signature (« t=…,v1=… ») sur le corps brut reçu. */
export async function verifyWebhookSignature(secret: string, rawBody: string, header: string, toleranceSeconds = 300): Promise<boolean> {
  const parts = Object.fromEntries(header.split(',').map(p => p.split('=') as [string, string]));
  const t = Number(parts.t);
  if (!t || !parts.v1 || Math.abs(Date.now() / 1000 - t) > toleranceSeconds) return false;
  const enc = new TextEncoder();
  const key = await crypto.subtle.importKey('raw', enc.encode(secret), {name: 'HMAC', hash: 'SHA-256'}, false, ['sign']);
  const mac = new Uint8Array(await crypto.subtle.sign('HMAC', key, enc.encode(`${t}.${rawBody}`)));
  const expected = Array.from(mac, b => b.toString(16).padStart(2, '0')).join('');
  if (expected.length !== parts.v1.length) return false;
  let diff = 0;
  for (let i = 0; i < expected.length; i++) diff |= expected.charCodeAt(i) ^ parts.v1.charCodeAt(i);
  return diff === 0;
}
