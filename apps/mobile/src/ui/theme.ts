import {useColorScheme} from 'react-native';

/** Palette inspirée de WhatsApp : fond clair ou sombre, un seul accent vert. */
const light = {
  dark: false,
  bg: '#FFFFFF', canvas: '#F0F2F5', card: '#FFFFFF', line: '#E3E8EB',
  text: '#111B21', soft: '#4A5A64',
  primary: '#008069', onPrimary: '#FFFFFF', tint: '#DDF5EC',
  danger: '#C0262D', dangerTint: '#FDE8E9',
  warn: '#8A5300', warnTint: '#FFF0CC',
  info: '#0B66A8', infoTint: '#E0F0FB',
  scrim: 'rgba(11,20,26,0.55)',
};
export type Palette = typeof light;
const dark: Palette = {
  dark: true,
  bg: '#0B141A', canvas: '#0B141A', card: '#17232B', line: '#27363F',
  text: '#E9EDEF', soft: '#AEBAC1',
  primary: '#00BF96', onPrimary: '#04150F', tint: '#0F3A30',
  danger: '#FF7B81', dangerTint: '#3C191C',
  warn: '#FFC866', warnTint: '#3A2C0E',
  info: '#73C2F5', infoTint: '#10304A',
  scrim: 'rgba(0,0,0,0.65)',
};

export const usePalette = (): Palette => (useColorScheme() === 'dark' ? dark : light);

/** Gros et gras : rien sous 15 pt, le texte courant à 18 pt. */
export const type = {
  display: {fontSize: 42, lineHeight: 50, fontWeight: '800'},
  title: {fontSize: 30, lineHeight: 37, fontWeight: '800'},
  heading: {fontSize: 22, lineHeight: 29, fontWeight: '700'},
  body: {fontSize: 18, lineHeight: 26, fontWeight: '500'},
  label: {fontSize: 18, lineHeight: 24, fontWeight: '700'},
  small: {fontSize: 15, lineHeight: 21, fontWeight: '600'},
} as const;

export const icon = {sm: 26, md: 32, lg: 44, xl: 72} as const;
export const space = {xs: 6, sm: 10, md: 16, lg: 24, xl: 36} as const;
export const radius = {sm: 14, md: 20, lg: 28, pill: 999} as const;
