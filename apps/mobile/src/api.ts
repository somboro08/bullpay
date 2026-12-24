import {ActivityItem, AuthMethod} from './types';

// Emulateur Android -> localhost:8080 (remplacer par l'URL HTTPS de production en release)
export const API_BASE_URL = 'http://10.0.2.2:8080';

export async function registerDevice(
  customerRef: string,
  pushToken: string,
  publicKeyPem?: string,
  platform: 'android' | 'ios' = 'android',
): Promise<void> {
  const payload: Record<string, string> = {
    customer_ref: customerRef.trim(),
    platform,
    push_token: pushToken,
  };
  if (publicKeyPem?.trim()) {
    payload.public_key_pem = publicKeyPem.trim();
  }
  const res = await fetch(`${API_BASE_URL}/v1/devices/register`, {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify(payload),
  });
  if (!res.ok) {
    throw new Error(`HTTP ${res.status}`);
  }
}

export async function fetchCustomerActivity(
  customerRef: string,
  status?: string,
): Promise<ActivityItem[]> {
  const qs = new URLSearchParams({limit: '50'});
  if (status && status !== 'ALL') {
    qs.set('status', status);
  }
  const res = await fetch(
    `${API_BASE_URL}/v1/customers/${encodeURIComponent(customerRef.trim())}/activity?${qs.toString()}`,
  );
  if (!res.ok) {
    throw new Error(`HTTP ${res.status}`);
  }
  const data = (await res.json()) as {items?: ActivityItem[]};
  return data.items ?? [];
}

export async function confirmPayment(
  paymentId: string,
  digits: string,
  authMethod: AuthMethod,
  pinProof?: string,
): Promise<ActivityItem> {
  const payload: Record<string, string> = {
    digits: digits.trim(),
    auth_method: authMethod,
  };
  if (pinProof?.trim()) {
    payload.pin_proof = pinProof.trim();
  }
  const res = await fetch(`${API_BASE_URL}/v1/payments/requests/${encodeURIComponent(paymentId)}/confirm`, {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify(payload),
  });
  if (!res.ok) {
    let message = `Validation impossible (HTTP ${res.status})`;
    try {
      const err = (await res.json()) as {error?: string};
      if (err.error) message = err.error;
    } catch {
      // Ignore parse error
    }
    throw new Error(message);
  }
  return (await res.json()) as ActivityItem;
}

export async function rejectPayment(paymentId: string, reason = 'user_cancelled'): Promise<void> {
  const res = await fetch(`${API_BASE_URL}/v1/payments/requests/${encodeURIComponent(paymentId)}/reject`, {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({reason}),
  });
  if (!res.ok) {
    throw new Error(`Refus impossible (HTTP ${res.status})`);
  }
}
