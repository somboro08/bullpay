import React, {useState} from 'react';
import {Pressable, View} from 'react-native';
import {ArrowLeft2, FingerScan} from 'iconsax-react-native';
import {Txt} from './kit';
import {icon, radius, space, usePalette} from './theme';

/** Clavier à 6 chiffres avec de grandes touches. Le PIN n'est jamais conservé. */
export function PinPad({onComplete, onBiometric, busy}: {
  onComplete: (pin: string) => void; onBiometric?: () => void; busy?: boolean;
}) {
  const c = usePalette();
  const [pin, setPin] = useState('');
  const press = (d: string) => {
    if (busy || pin.length >= 6) {
      return;
    }
    const next = pin + d;
    setPin(next);
    if (next.length === 6) {
      setTimeout(() => {
        setPin('');
        onComplete(next);
      }, 120);
    }
  };
  const key = (content: React.ReactNode, onPress?: () => void, label?: string) => (
    <Pressable key={label} accessibilityRole="button" accessibilityLabel={label} onPress={onPress} disabled={!onPress}
      style={({pressed}) => ({width: 84, height: 72, borderRadius: radius.pill, alignItems: 'center', justifyContent: 'center',
        backgroundColor: pressed ? c.tint : 'transparent'})}>
      {content}
    </Pressable>
  );
  const digit = (d: string) => key(<Txt kind="display">{d}</Txt>, () => press(d), d);
  return (
    <View style={{alignItems: 'center', gap: space.sm, opacity: busy ? 0.4 : 1}}>
      <View accessibilityLabel={`${pin.length} chiffres saisis sur 6`} style={{flexDirection: 'row', gap: space.md, marginBottom: space.md}}>
        {[0, 1, 2, 3, 4, 5].map(i => (
          <View key={i} style={{width: 22, height: 22, borderRadius: 11, borderWidth: 3, borderColor: c.primary,
            backgroundColor: i < pin.length ? c.primary : 'transparent'}} />
        ))}
      </View>
      {['123', '456', '789'].map(row => (
        <View key={row} style={{flexDirection: 'row', gap: space.lg}}>{row.split('').map(digit)}</View>
      ))}
      <View style={{flexDirection: 'row', gap: space.lg}}>
        {onBiometric
          ? key(<FingerScan size={icon.lg} color={c.primary} variant="Bold" />, onBiometric, 'Biométrie')
          : key(null, undefined, 'vide')}
        {digit('0')}
        {key(<ArrowLeft2 size={icon.md} color={c.text} variant="Bold" />, () => setPin(pin.slice(0, -1)), 'Effacer')}
      </View>
    </View>
  );
}
