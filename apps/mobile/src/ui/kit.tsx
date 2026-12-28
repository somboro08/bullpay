import React, {useEffect, useRef} from 'react';
import {
  ActivityIndicator, Animated, KeyboardAvoidingView, Modal, Platform, Pressable, RefreshControl,
  ScrollView, StyleProp, Text, TextInput, TextInputProps, TextStyle, View, ViewStyle,
} from 'react-native';
import {ArrowLeft, ArrowRight2, Danger} from 'iconsax-react-native';
import type {Icon} from './icon';
import {icon, radius, space, type, usePalette} from './theme';

export function Txt({kind = 'body', color, center, style, children, lines}: {
  kind?: keyof typeof type; color?: string; center?: boolean; lines?: number;
  style?: StyleProp<TextStyle>; children: React.ReactNode;
}) {
  const c = usePalette();
  return (
    <Text numberOfLines={lines} maxFontSizeMultiplier={1.4}
      style={[type[kind], {color: color ?? c.text}, center && {textAlign: 'center'}, style]}>
      {children}
    </Text>
  );
}

/** Apparition en fondu avec un léger glissement vers le haut. */
export function Appear({delay = 0, children, style}: {delay?: number; children: React.ReactNode; style?: StyleProp<ViewStyle>}) {
  const v = useRef(new Animated.Value(0)).current;
  useEffect(() => {
    Animated.timing(v, {toValue: 1, duration: 260, delay, useNativeDriver: true}).start();
  }, [v, delay]);
  const translateY = v.interpolate({inputRange: [0, 1], outputRange: [14, 0]});
  return <Animated.View style={[{opacity: v, transform: [{translateY}]}, style]}>{children}</Animated.View>;
}

export function Button({label, onPress, icon: I, tone = 'primary', busy, disabled}: {
  label: string; onPress: () => void; icon?: Icon; tone?: 'primary' | 'soft' | 'danger' | 'plain';
  busy?: boolean; disabled?: boolean;
}) {
  const c = usePalette();
  const [bg, fg] = {
    primary: [c.primary, c.onPrimary], soft: [c.tint, c.text],
    danger: [c.dangerTint, c.danger], plain: ['transparent', c.primary],
  }[tone];
  return (
    <Pressable accessibilityRole="button" accessibilityState={{disabled: disabled || busy}}
      disabled={disabled || busy} onPress={onPress}
      style={({pressed}) => ({
        minHeight: 60, borderRadius: radius.pill, backgroundColor: bg, flexDirection: 'row',
        alignItems: 'center', justifyContent: 'center', gap: space.sm, paddingHorizontal: space.lg,
        opacity: disabled ? 0.45 : pressed ? 0.8 : 1, transform: [{scale: pressed ? 0.98 : 1}],
      })}>
      {busy ? <ActivityIndicator color={fg} size="large" /> : (
        <>
          {I ? <I size={icon.sm} color={fg} variant="Bold" /> : null}
          <Txt kind="label" color={fg}>{label}</Txt>
        </>
      )}
    </Pressable>
  );
}

export function IconButton({icon: I, label, onPress}: {icon: Icon; label: string; onPress: () => void}) {
  const c = usePalette();
  return (
    <Pressable accessibilityRole="button" accessibilityLabel={label} onPress={onPress}
      style={({pressed}) => ({width: 56, height: 56, borderRadius: radius.pill, alignItems: 'center',
        justifyContent: 'center', backgroundColor: pressed ? c.tint : 'transparent'})}>
      <I size={icon.md} color={c.text} variant="Bold" />
    </Pressable>
  );
}

export function Header({title, onBack, left, right}: {
  title: string; onBack?: () => void; left?: React.ReactNode; right?: React.ReactNode;
}) {
  const c = usePalette();
  return (
    <View style={{flexDirection: 'row', alignItems: 'center', minHeight: 72, paddingHorizontal: space.sm,
      backgroundColor: c.bg, borderBottomWidth: 1, borderBottomColor: c.line}}>
      {onBack ? <IconButton icon={ArrowLeft} label="Retour" onPress={onBack} /> : left}
      <Txt kind="title" lines={1} style={{flex: 1, marginLeft: space.sm}}>{title}</Txt>
      {right}
    </View>
  );
}

export function Screen({children, header, footer, refreshing, onRefresh, padded = true}: {
  children: React.ReactNode; header?: React.ReactNode; footer?: React.ReactNode;
  refreshing?: boolean; onRefresh?: () => void; padded?: boolean;
}) {
  const c = usePalette();
  return (
    <KeyboardAvoidingView behavior={Platform.OS === 'ios' ? 'padding' : undefined} style={{flex: 1, backgroundColor: c.canvas}}>
      {header}
      <ScrollView keyboardShouldPersistTaps="handled"
        contentContainerStyle={{flexGrow: 1, padding: padded ? space.md : 0, gap: space.md}}
        refreshControl={onRefresh ? <RefreshControl refreshing={!!refreshing} onRefresh={onRefresh} colors={[c.primary]} /> : undefined}>
        {children}
      </ScrollView>
      {footer ? <View style={{padding: space.md, gap: space.sm, backgroundColor: c.canvas}}>{footer}</View> : null}
    </KeyboardAvoidingView>
  );
}

export function Card({children, style}: {children: React.ReactNode; style?: StyleProp<ViewStyle>}) {
  const c = usePalette();
  return <View style={[{backgroundColor: c.card, borderRadius: radius.md, padding: space.md, gap: space.sm}, style]}>{children}</View>;
}

/** Ligne façon liste de conversations : grosse pastille, titre, détail, valeur. */
export function Row({icon: I, title, detail, value, note, tone, onPress}: {
  icon: Icon; title: string; detail?: string; value?: string; note?: string;
  tone?: 'ok' | 'warn' | 'danger' | 'info' | 'muted'; onPress?: () => void;
}) {
  const c = usePalette();
  const [bg, fg] = {
    ok: [c.tint, c.primary], warn: [c.warnTint, c.warn], danger: [c.dangerTint, c.danger],
    info: [c.infoTint, c.info], muted: [c.line, c.soft],
  }[tone ?? 'ok'];
  return (
    <Pressable onPress={onPress} disabled={!onPress} accessibilityRole={onPress ? 'button' : undefined}
      style={({pressed}) => ({flexDirection: 'row', alignItems: 'center', gap: space.md, minHeight: 88,
        paddingHorizontal: space.md, paddingVertical: space.sm, backgroundColor: pressed ? c.tint : c.card,
        borderBottomWidth: 1, borderBottomColor: c.line})}>
      <View style={{width: 58, height: 58, borderRadius: radius.pill, backgroundColor: bg, alignItems: 'center', justifyContent: 'center'}}>
        <I size={icon.md} color={fg} variant="Bold" />
      </View>
      <View style={{flex: 1}}>
        <Txt kind="label" lines={1}>{title}</Txt>
        {detail ? <Txt kind="small" color={c.soft} lines={2}>{detail}</Txt> : null}
      </View>
      {value || note ? (
        <View style={{alignItems: 'flex-end'}}>
          {value ? <Txt kind="label">{value}</Txt> : null}
          {note ? <Txt kind="small" color={fg}>{note}</Txt> : null}
        </View>
      ) : onPress ? <ArrowRight2 size={icon.sm} color={c.soft} variant="Bold" /> : null}
    </Pressable>
  );
}

export function Field({label, ...props}: TextInputProps & {label: string}) {
  const c = usePalette();
  const [focus, setFocus] = React.useState(false);
  return (
    <View style={{gap: space.xs}}>
      <Txt kind="small" color={c.soft}>{label}</Txt>
      <TextInput accessibilityLabel={label} placeholderTextColor={c.soft} {...props}
        onFocus={() => setFocus(true)} onBlur={() => setFocus(false)}
        style={[{minHeight: 62, borderRadius: radius.sm, borderWidth: 2, borderColor: focus ? c.primary : c.line,
          backgroundColor: c.card, color: c.text, fontSize: 20, fontWeight: '600', paddingHorizontal: space.md},
          props.multiline && {minHeight: 124, paddingVertical: space.sm, textAlignVertical: 'top'}, props.style]} />
    </View>
  );
}

export function Segmented<T extends string>({options, value, onChange}: {
  options: {key: T; label: string}[]; value: T; onChange: (v: T) => void;
}) {
  const c = usePalette();
  return (
    <View accessibilityRole="tablist" style={{flexDirection: 'row', backgroundColor: c.bg, borderBottomWidth: 1, borderBottomColor: c.line}}>
      {options.map(o => {
        const on = o.key === value;
        return (
          <Pressable key={o.key} accessibilityRole="tab" accessibilityState={{selected: on}} onPress={() => onChange(o.key)}
            style={{flex: 1, minHeight: 58, alignItems: 'center', justifyContent: 'center', borderBottomWidth: 4,
              borderBottomColor: on ? c.primary : 'transparent'}}>
            <Txt kind="label" color={on ? c.primary : c.soft}>{o.label}</Txt>
          </Pressable>
        );
      })}
    </View>
  );
}

export function Chips<T extends string>({options, value, onChange}: {
  options: {key: T; label: string}[]; value: T; onChange: (v: T) => void;
}) {
  const c = usePalette();
  return (
    <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{gap: space.sm}}>
      {options.map(o => {
        const on = o.key === value;
        return (
          <Pressable key={o.key} accessibilityRole="button" accessibilityState={{selected: on}} onPress={() => onChange(o.key)}
            style={{minHeight: 48, justifyContent: 'center', paddingHorizontal: space.md, borderRadius: radius.pill,
              backgroundColor: on ? c.primary : c.card}}>
            <Txt kind="small" color={on ? c.onPrimary : c.text}>{o.label}</Txt>
          </Pressable>
        );
      })}
    </ScrollView>
  );
}

export function Skeleton({rows = 4}: {rows?: number}) {
  const c = usePalette();
  const v = useRef(new Animated.Value(0.45)).current;
  useEffect(() => {
    const loop = Animated.loop(Animated.sequence([
      Animated.timing(v, {toValue: 1, duration: 650, useNativeDriver: true}),
      Animated.timing(v, {toValue: 0.45, duration: 650, useNativeDriver: true}),
    ]));
    loop.start();
    return () => loop.stop();
  }, [v]);
  return (
    <Animated.View accessibilityLabel="Chargement" style={{opacity: v, gap: space.sm}}>
      {Array.from({length: rows}, (_, i) => (
        <View key={i} style={{height: 84, borderRadius: radius.md, backgroundColor: c.line}} />
      ))}
    </Animated.View>
  );
}

export function State({icon: I, title, text, action, onAction, tone}: {
  icon: Icon; title: string; text?: string; action?: string; onAction?: () => void; tone?: 'danger';
}) {
  const c = usePalette();
  return (
    <Appear style={{alignItems: 'center', gap: space.md, padding: space.lg}}>
      <View style={{width: 128, height: 128, borderRadius: radius.pill, alignItems: 'center', justifyContent: 'center',
        backgroundColor: tone ? c.dangerTint : c.tint}}>
        <I size={icon.xl} color={tone ? c.danger : c.primary} variant="Bold" />
      </View>
      <Txt kind="heading" center>{title}</Txt>
      {text ? <Txt color={c.soft} center>{text}</Txt> : null}
      {action && onAction ? <Button label={action} onPress={onAction} /> : null}
    </Appear>
  );
}

export function ErrorText({message}: {message: string}) {
  const c = usePalette();
  if (!message) {
    return null;
  }
  return (
    <View accessibilityLiveRegion="polite" style={{flexDirection: 'row', gap: space.sm, alignItems: 'center',
      backgroundColor: c.dangerTint, borderRadius: radius.sm, padding: space.md}}>
      <Danger size={icon.sm} color={c.danger} variant="Bold" />
      <Txt kind="small" color={c.danger} style={{flex: 1}}>{message}</Txt>
    </View>
  );
}

/** Feuille qui monte du bas. La fermer n'annule jamais un paiement. */
export function Sheet({onClose, children}: {onClose: () => void; children: React.ReactNode}) {
  const c = usePalette();
  const v = useRef(new Animated.Value(0)).current;
  useEffect(() => {
    Animated.spring(v, {toValue: 1, useNativeDriver: true, bounciness: 4}).start();
  }, [v]);
  const close = () => Animated.timing(v, {toValue: 0, duration: 180, useNativeDriver: true}).start(onClose);
  return (
    <Modal transparent visible onRequestClose={close} animationType="none" statusBarTranslucent>
      <Animated.View style={{flex: 1, justifyContent: 'flex-end', backgroundColor: c.scrim, opacity: v.interpolate({inputRange: [0, 0.6], outputRange: [0, 1], extrapolate: 'clamp'})}}>
        <Pressable accessibilityLabel="Fermer" style={{flex: 1, minHeight: 40}} onPress={close} />
        <Animated.View style={{maxHeight: '92%', backgroundColor: c.bg, borderTopLeftRadius: radius.lg, borderTopRightRadius: radius.lg,
          transform: [{translateY: v.interpolate({inputRange: [0, 1], outputRange: [600, 0]})}]}}>
          <View style={{alignSelf: 'center', width: 56, height: 6, borderRadius: 3, backgroundColor: c.line, marginTop: space.sm}} />
          <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={{padding: space.lg, gap: space.md}}>
            {children}
          </ScrollView>
        </Animated.View>
      </Animated.View>
    </Modal>
  );
}
