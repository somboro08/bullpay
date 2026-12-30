import {API_URL} from '../config';
import {native} from './native';

export type Status = 'PENDING' | 'PROCESSING' | 'UNKNOWN' | 'APPROVED' | 'REJECTED' | 'CANCELLED' | 'EXPIRED' | 'FAILED';

export interface Payment {
  id: string; status: Status; amount_minor: number; currency: string; merchant_name: string;
  description: string; settlement_rail: string; require_digits_match: boolean;
  expires_at: string; created_at: string; resolved_at?: string;
}
export interface User {id: string; phone: string; first_name: string; last_name: string; email: string; has_pin: boolean}
export interface Tokens {access_token: string; refresh_token: string}
export interface Provider {rail: string; name: string; available: boolean; note?: string; collect: boolean}
export interface PayLink {
  code: string; title: string; description: string; amount_minor: number; currency: string;
  max_uses: number; uses: number; disabled: boolean; expires_at?: string; url: string;
}
export interface Catalog {id: string; name: string; description: string; status: 'draft' | 'published' | 'archived'; url: string}
export interface Product {
  url: string;
  id: string; title: string; description: string; price_minor: number; currency: string; stock: number;
  active: boolean; sale_mode: string; images: string[]; variants: {id: string; name: string; price_minor: number; stock: number}[];
}
export interface Page<T> {items: T[]; total: number}

export class ApiError extends Error {
  constructor(readonly status: number, readonly code: string, message: string) {
    super(message);
  }
}

/** Hors développement, seul le HTTPS passe ; 10.0.2.2 désigne le PC hôte de l'émulateur. */
const DEFAULT_URL = API_URL || (__DEV__ ? 'http://10.0.2.2:8080' : 'https://');

/** Sans adresse intégrée à la compilation, l'utilisateur peut la saisir. */
export const serverIsConfigurable = __DEV__ || !API_URL;

let baseUrl = DEFAULT_URL;
let tokens: Tokens | null = null;
let onSignedOut: () => void = () => {};
let refreshing: Promise<boolean> | null = null;

export const getBaseUrl = () => baseUrl;
export async function setBaseUrl(url: string) {
  baseUrl = url.trim().replace(/\/+$/, '') || DEFAULT_URL;
  await native.secureSet('api_url', baseUrl);
}

export async function restoreSession(signedOut: () => void): Promise<boolean> {
  onSignedOut = signedOut;
  // La feuille flottante peut démarrer pendant un renouvellement de l'application.
  await refreshing;
  baseUrl = (await native.secureGet('api_url')) || DEFAULT_URL;
  const raw = await native.secureGet('tokens');
  tokens = raw ? (JSON.parse(raw) as Tokens) : null;
  return !!tokens;
}
export async function setTokens(t: Tokens | null) {
  tokens = t;
  await (t ? native.secureSet('tokens', JSON.stringify(t)) : native.secureRemove('tokens'));
}

async function send(path: string, method: string, body: unknown): Promise<Response> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 70000);
  try {
    return await fetch(baseUrl + path, {
      method,
      signal: controller.signal,
      headers: {'Content-Type': 'application/json', ...(tokens ? {Authorization: `Bearer ${tokens.access_token}`} : {})},
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError(0, 'network', 'Pas de connexion au serveur. Vérifiez votre réseau.');
  } finally {
    clearTimeout(timer);
  }
}

/** Un seul renouvellement à la fois : le jeton de rafraîchissement est à usage unique. */
function refresh(): Promise<boolean> {
  refreshing ??= (async () => {
    const res = await send('/v1/auth/refresh', 'POST', {refresh_token: tokens?.refresh_token});
    if (res.ok) {
      await setTokens((await res.json()) as Tokens);
      return true;
    }
    if (res.status === 401) {
      await setTokens(null);
      onSignedOut();
    }
    return false;
  })().finally(() => (refreshing = null));
  return refreshing;
}

export async function api<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  let res = await send(path, method, body);
  if (res.status === 401 && tokens && (!path.startsWith('/v1/auth/') || path === '/v1/auth/logout')) {
    const code = ((await res.clone().json().catch(() => ({}))) as {code?: string}).code;
    if (code === 'unauthorized' && (await refresh())) {
      res = await send(path, method, body);
    }
  }
  const data = (await res.json().catch(() => ({}))) as {error?: string; code?: string};
  if (!res.ok) {
    throw new ApiError(res.status, data.code ?? 'unknown', data.error ?? `Erreur ${res.status}`);
  }
  return data as T;
}
