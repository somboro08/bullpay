import {Clock, CloseCircle, InfoCircle, Refresh2, TickCircle} from 'iconsax-react-native';
import type {Icon} from '../ui/icon';
import {Status} from './api';

const decimals: Record<string, number> = {XOF: 0, XAF: 0, GNF: 0, RWF: 0, UGX: 0};

/** Les montants circulent en unités mineures entières. */
export function money(minor: number, currency: string): string {
  const d = decimals[currency] ?? 2;
  const [whole, frac] = (minor / 10 ** d).toFixed(d).split('.');
  const grouped = whole.replace(/\B(?=(\d{3})+(?!\d))/g, '\u202F');
  return `${grouped}${frac ? ',' + frac : ''} ${currency}`;
}

/** Saisie utilisateur vers unités mineures ; 0 si invalide. */
export function toMinor(input: string, currency: string): number {
  const d = decimals[currency] ?? 2;
  const match = input.replace(/\s/g, '').replace(',', '.').match(/^(\d{1,9})(?:\.(\d+))?$/);
  if (!match || (match[2]?.length ?? 0) > d) {
    return 0;
  }
  return Number(match[1]) * 10 ** d + Number((match[2] ?? '').padEnd(d, '0') || 0);
}

export function when(iso: string): string {
  const date = new Date(iso);
  const two = (n: number) => String(n).padStart(2, '0');
  const time = `${two(date.getHours())}:${two(date.getMinutes())}`;
  return date.toDateString() === new Date().toDateString()
    ? `Aujourd'hui ${time}`
    : `${two(date.getDate())}/${two(date.getMonth() + 1)}/${date.getFullYear()} ${time}`;
}

export const statusInfo: Record<Status, {label: string; tone: 'ok' | 'warn' | 'danger' | 'info' | 'muted'; icon: Icon}> = {
  PENDING: {label: 'À valider', tone: 'warn', icon: Clock},
  PROCESSING: {label: 'En cours', tone: 'info', icon: Refresh2},
  UNKNOWN: {label: 'À vérifier', tone: 'info', icon: InfoCircle},
  APPROVED: {label: 'Payé', tone: 'ok', icon: TickCircle},
  REJECTED: {label: 'Refusé', tone: 'danger', icon: CloseCircle},
  CANCELLED: {label: 'Annulé', tone: 'muted', icon: CloseCircle},
  EXPIRED: {label: 'Expiré', tone: 'muted', icon: Clock},
  FAILED: {label: 'Échoué', tone: 'danger', icon: CloseCircle},
};
