export const API_BASE = process.env.NEXT_PUBLIC_API_URL ?? 'http://localhost:8080';

export type Status = 'PENDING' | 'PROCESSING' | 'UNKNOWN' | 'APPROVED' | 'REJECTED' | 'CANCELLED' | 'EXPIRED' | 'FAILED';

export const STATUS: Record<Status, {label: string; tone: string}> = {
  PENDING: {label: 'En attente', tone: 'warn'},
  PROCESSING: {label: 'En cours', tone: 'info'},
  UNKNOWN: {label: 'À vérifier', tone: 'info'},
  APPROVED: {label: 'Payé', tone: 'ok'},
  REJECTED: {label: 'Refusé', tone: 'ko'},
  CANCELLED: {label: 'Annulé', tone: 'muted'},
  EXPIRED: {label: 'Expiré', tone: 'muted'},
  FAILED: {label: 'Échoué', tone: 'ko'},
};

export const isFinal = (s: Status) => !['PENDING', 'PROCESSING', 'UNKNOWN'].includes(s);

export interface Payment {
  id: string;
  status: Status;
  amount_minor: number;
  currency: string;
  merchant_name: string;
  description: string;
  deep_link: string;
  settlement_rail: string;
  expires_at: string;
  created_at: string;
  customer_ref?: string;
  merchant_ref?: string;
  payment_url?: string;
}

export async function api<T>(path: string, init: {method?: string; body?: unknown; key?: string; headers?: Record<string, string>} = {}): Promise<T> {
  const res = await fetch(API_BASE + path, {
    method: init.method ?? 'GET',
    headers: {
      ...(init.body === undefined ? {} : {'Content-Type': 'application/json'}),
      ...(init.key ? {'X-API-Key': init.key} : {}),
      ...init.headers,
    },
    body: init.body === undefined ? undefined : JSON.stringify(init.body),
  }).catch(() => {
    throw new Error('Serveur injoignable. Vérifiez votre connexion.');
  });
  const data = (await res.json().catch(() => ({}))) as {error?: string};
  if (!res.ok) throw new Error(data.error ?? `Erreur ${res.status}`);
  return data as T;
}

const ZERO_DECIMALS = ['XOF', 'XAF', 'GNF', 'RWF', 'UGX'];

export function money(minor: number, currency: string): string {
  const d = ZERO_DECIMALS.includes(currency) ? 0 : 2;
  return `${(minor / 10 ** d).toLocaleString('fr-FR', {minimumFractionDigits: d})} ${currency}`;
}
