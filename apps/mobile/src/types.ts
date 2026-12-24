export type PaymentStatus = 'PENDING' | 'APPROVED' | 'REJECTED' | 'EXPIRED';

export interface ActivityItem {
  id: string;
  status: PaymentStatus;
  amount_minor: number;
  currency: string;
  merchant_name: string;
  description: string;
  deep_link: string;
  require_digits_match: boolean;
  expires_at: string;
  created_at?: string;
  resolved_at?: string;
}

export type AuthMethod = 'biometric' | 'pin';
