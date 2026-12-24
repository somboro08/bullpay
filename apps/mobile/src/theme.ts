import {Platform} from 'react-native';

/**
 * Bullpay Design System — Source unique de vérité
 * Fusion des tokens Kimi (boutons pilules contrastés), Meta (surfaces & typographie)
 * et Flex (fond sombre teinté #0F120F & accentuation #22C55E).
 */
export const colors = {
  // Surfaces & fonds
  bgCanvas: '#0F120F',
  bgSurface: '#1B1F1C',
  bgSurfaceElevated: '#242628',

  // Bordures & séparateurs
  borderSubtle: 'rgba(255, 255, 255, 0.08)',
  borderStrong: 'rgba(255, 255, 255, 0.14)',

  // Textes
  textPrimary: '#F5F5F5',
  textSecondary: '#9CA3AF',
  textMuted: '#8E9297',

  // Boutons pilule (Kimi)
  btnPrimaryBg: '#EDEDED',
  btnPrimaryFg: '#0A0A0A',
  btnSecondaryBg: '#2A2D2B',
  btnSecondaryFg: '#FFFFFF',

  // Accents & états
  accentPrimary: '#22C55E',
  accentPrimarySoft: 'rgba(34, 197, 94, 0.14)',
  accentPrimaryTint: 'rgba(34, 197, 94, 0.08)',
  accentSecondary: '#4B9CF5',
  accentSecondarySoft: 'rgba(75, 156, 245, 0.14)',

  warning: '#F59E0B',
  warningSoft: 'rgba(245, 158, 11, 0.14)',
  danger: '#EF4444',
  dangerSoft: 'rgba(239, 68, 68, 0.14)',
} as const;

export const fontFamily = Platform.select({
  ios: 'SF Pro Display',
  android: 'Inter',
  default: 'sans-serif',
});

export const typography = {
  h1: {
    fontFamily,
    fontSize: 27,
    fontWeight: '700' as const,
    lineHeight: 32,
    letterSpacing: -0.54,
  },
  subtitle: {
    fontFamily,
    fontSize: 17,
    fontWeight: '600' as const,
    lineHeight: 23,
  },
  item: {
    fontFamily,
    fontSize: 15.5,
    fontWeight: '500' as const,
    lineHeight: 19,
  },
  body: {
    fontFamily,
    fontSize: 14,
    fontWeight: '400' as const,
    lineHeight: 21,
  },
  caption: {
    fontFamily,
    fontSize: 12,
    fontWeight: '400' as const,
    lineHeight: 16,
  },
} as const;

export const spacing = {
  screenX: 16,
  containerNarrow: 20,
  sectionGap: 24,
  cardPadding: 16,
  buttonGap: 12,
  buttonHeight: 52,
} as const;

export const radius = {
  sm: 12,
  card: 16,
  media: 22,
  pill: 9999,
} as const;
