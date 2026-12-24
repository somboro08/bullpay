export type PaymentStatus = 'PENDING' | 'APPROVED' | 'REJECTED' | 'EXPIRED';

export interface CreatePaymentRequestInput {
  amount_minor: number;
  currency: string;
  merchant_ref: string;
  description: string;
  customer_ref?: string;
  webhook_url?: string;
  require_digits_match?: boolean;
  expires_in_seconds?: number;
  idempotency_key?: string;
}

export interface PaymentRequest {
  id: string;
  status: PaymentStatus;
  amount_minor: number;
  currency: string;
  merchant_id: string;
  merchant_name: string;
  merchant_ref: string;
  description: string;
  customer_ref?: string;
  confirm_digits?: string;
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

  /** Public (web ou mobile) : récupère l'état d'une session de paiement. */
  async getPublicPayment(id: string): Promise<PublicPaymentView> {
    const res = await fetch(`${this.baseUrl}/v1/payments/requests/${encodeURIComponent(id)}`);
    if (!res.ok) {
      throw new Error(`Bullpay lookup failed (${res.status})`);
    }
    return (await res.json()) as PublicPaymentView;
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
