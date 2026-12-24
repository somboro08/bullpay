export type PaymentStatus = 'PENDING' | 'APPROVED' | 'REJECTED' | 'EXPIRED';
export type SettlementRail = 'wallet' | 'mtn_momo' | 'moov_money' | 'wave';

export interface CreatePaymentRequestInput {
  amount_minor: number;
  currency: string;
  merchant_ref: string;
  description: string;
  customer_ref?: string;
  settlement_rail?: SettlementRail;
  webhook_url?: string;
  require_digits_match?: boolean;
  expires_in_seconds?: number;
  idempotency_key?: string;
}

export interface PaymentRequest {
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
  auth_method?: 'biometric' | 'pin';
  reject_reason?: string;
  settlement_rail?: SettlementRail;
  settlement_ref?: string;
  settled_at?: string;
  payment_url: string;
  deep_link: string;
  push_dispatched: boolean;
  expires_at: string;
  created_at: string;
  resolved_at?: string;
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

export interface LedgerEntry {
  id: number;
  payment_request_id: string;
  account_id: string;
  direction: 'DEBIT' | 'CREDIT';
  amount_minor: number;
  currency: string;
  created_at: string;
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

export interface MerchantSummary {
  id: string;
  name: string;
  api_key_prefix: string;
  default_webhook?: string;
  is_verified: boolean;
  created_at: string;
}

export interface BullpayOptions {
  baseUrl: string;
  /** À fournir UNIQUEMENT côté serveur (Node/Edge). Ne jamais exposer dans le navigateur ! */
  apiKey?: string;
}

export class BullpayClient {
  private readonly baseUrl: string;
  private readonly apiKey?: string;

  constructor(options: BullpayOptions) {
    this.baseUrl = options.baseUrl.replace(/\/+$/, '');
    this.apiKey = options.apiKey;
  }

  /** Côté serveur : crée une session de paiement et déclenche le push mobile si customer_ref est connu. */
  async createPaymentRequest(input: CreatePaymentRequestInput): Promise<PaymentRequest> {
    if (!this.apiKey) {
      throw new Error('apiKey est requis pour createPaymentRequest (usage serveur uniquement).');
    }

    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      'X-API-Key': this.apiKey,
    };
    if (input.idempotency_key) {
      headers['Idempotency-Key'] = input.idempotency_key;
    }

    const {idempotency_key: _ignored, ...payload} = input;
    const res = await fetch(`${this.baseUrl}/v1/payments/requests`, {
      method: 'POST',
      headers,
      body: JSON.stringify(payload),
    });

    if (!res.ok) {
      const errBody = await res.text();
      throw new Error(`Bullpay API error (${res.status}): ${errBody}`);
    }
    return (await res.json()) as PaymentRequest;
  }

  /** Côté serveur : liste les demandes de paiement du marchand authentifié. */
  async listPayments(params: {status?: PaymentStatus; q?: string; limit?: number; offset?: number} = {}): Promise<{items: PaymentRequest[]; total: number}> {
    if (!this.apiKey) {
      throw new Error('apiKey est requis pour listPayments (usage serveur uniquement).');
    }
    const qs = new URLSearchParams();
    if (params.status) qs.set('status', params.status);
    if (params.q) qs.set('q', params.q);
    if (params.limit) qs.set('limit', String(params.limit));
    if (params.offset) qs.set('offset', String(params.offset));
    const res = await fetch(`${this.baseUrl}/v1/payments/requests?${qs.toString()}`, {
      headers: {'X-API-Key': this.apiKey},
    });
    if (!res.ok) {
      throw new Error(`Bullpay list failed (${res.status})`);
    }
    return (await res.json()) as {items: PaymentRequest[]; total: number};
  }

  /** Côté serveur : récupère les KPIs agrégés du marchand. */
  async getStats(): Promise<PaymentStats> {
    if (!this.apiKey) {
      throw new Error('apiKey est requis pour getStats (usage serveur uniquement).');
    }
    const res = await fetch(`${this.baseUrl}/v1/payments/stats`, {
      headers: {'X-API-Key': this.apiKey},
    });
    if (!res.ok) {
      throw new Error(`Bullpay stats failed (${res.status})`);
    }
    return (await res.json()) as PaymentStats;
  }

  /** Public (web ou mobile) : récupère l'état d'une session de paiement. */
  async getPublicPayment(id: string): Promise<PublicPaymentView> {
    const res = await fetch(`${this.baseUrl}/v1/payments/requests/${encodeURIComponent(id)}`);
    if (!res.ok) {
      throw new Error(`Bullpay lookup failed (${res.status})`);
    }
    return (await res.json()) as PublicPaymentView;
  }

  /** Mobile : récupère le fil d'activité public d'un utilisateur. */
  async getCustomerActivity(customerRef: string, limit = 50): Promise<{items: PublicPaymentView[]; total: number}> {
    const res = await fetch(`${this.baseUrl}/v1/customers/${encodeURIComponent(customerRef)}/activity?limit=${limit}`);
    if (!res.ok) {
      throw new Error(`Bullpay activity failed (${res.status})`);
    }
    return (await res.json()) as {items: PublicPaymentView[]; total: number};
  }

  /**
   * Utilitaire navigateur : surveille la validation du paiement jusqu'à résolution ou expiration.
   */
  async waitForResolution(
    id: string,
    opts: {intervalMs?: number; timeoutMs?: number; signal?: AbortSignal} = {},
  ): Promise<PublicPaymentView> {
    const intervalMs = opts.intervalMs ?? 2000;
    const deadline = Date.now() + (opts.timeoutMs ?? 5 * 60 * 1000);

    while (Date.now() < deadline) {
      if (opts.signal?.aborted) {
        throw new Error('Polling annulé.');
      }
      const view = await this.getPublicPayment(id);
      if (view.status !== 'PENDING') {
        return view;
      }
      await new Promise(resolve => setTimeout(resolve, intervalMs));
    }
    throw new Error('Délai d’attente dépassé pour la validation du paiement.');
  }

  /**
   * Génère un intent:// Android qui échappe proprement les navigateurs intégrés
   * de Facebook, Instagram ou TikTok quand l'app Bullpay est installée.
   */
  buildAndroidIntentUrl(paymentId: string, fallbackWebUrl: string, packageName = 'com.bullpay'): string {
    const encodedFallback = encodeURIComponent(fallbackWebUrl);
    return `intent://pay/${encodeURIComponent(paymentId)}#Intent;scheme=bullpay;package=${packageName};S.browser_fallback_url=${encodedFallback};end`;
  }
}
