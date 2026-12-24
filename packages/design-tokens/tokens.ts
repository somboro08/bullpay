/**
 * Bullpay Design Tokens — Alignés sur les maquettes de référence.
 * Palette : noir-gris mat (#0D0D0D), surfaces #1A1A1C, jaune ambré (#FFC107),
 * conteneurs teintés #332908 / #2B2205, boutons full-pill et barre sync #0F2D1D.
 */
export const BullpayColors = {
  bg: '#0D0D0D',
  bgElevated: '#141416',
  surface: '#1A1A1C',
  surfaceStrong: '#202023',
  surfaceHover: '#26262A',

  border: 'rgba(255, 255, 255, 0.08)',
  borderStrong: 'rgba(255, 255, 255, 0.14)',
  borderFocus: '#FFC107',

  text: '#FFFFFF',
  textSecondary: '#A1A1A6',
  textMuted: '#84848A',
  textDim: '#5C5C62',

  yellow: '#FFC107',
  yellowText: '#F5C13A',
  yellowHover: '#FFCA2C',
  yellowActive: '#E6AC00',
  yellowTint: '#2B2205',
  yellowBadge: '#332908',
  yellowSoft: 'rgba(255, 193, 7, 0.14)',
  yellowInk: '#0D0D0D',

  success: '#3DD68C',
  successBg: '#0F2D1D',
  warningBg: '#2E2406',
  danger: '#F06A78',
  dangerSoft: 'rgba(240, 106, 120, 0.12)',
} as const;

export const BullpayRadius = {
  sm: 12,
  md: 16,
  lg: 20,
  xl: 24,
  pill: 9999,
} as const;

export const BullpayMotion = {
  durationFast: 160,
  durationBase: 260,
  durationModal: 320,
  easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
} as const;
