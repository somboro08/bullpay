import React, {createContext, useContext, useEffect, useRef, useState} from 'react';
import {Animated, BackHandler, StyleSheet, View} from 'react-native';

export type Route = {name: string; params?: Record<string, string>; key: string};
type Nav = {push: (name: string, params?: Record<string, string>) => void; back: () => void};

const NavContext = createContext<Nav>({push: () => {}, back: () => {}});
export const useNav = () => useContext(NavContext);

/** Couche affichée en fondu enchaîné, avec un léger glissement latéral. */
export function Layer({active, hidden, slide = 36, children}: {
  active: boolean; hidden: boolean; slide?: number; children: React.ReactNode;
}) {
  const v = useRef(new Animated.Value(0)).current;
  useEffect(() => {
    Animated.timing(v, {toValue: active ? 1 : 0, duration: 240, useNativeDriver: true}).start();
  }, [active, v]);
  return (
    <Animated.View pointerEvents={active ? 'auto' : 'none'} importantForAccessibility={active ? 'auto' : 'no-hide-descendants'}
      style={[StyleSheet.absoluteFill, {opacity: v, display: hidden ? 'none' : 'flex',
        transform: [{translateX: v.interpolate({inputRange: [0, 1], outputRange: [slide, 0]})}]}]}>
      {children}
    </Animated.View>
  );
}

/** Pile de pages : les écrans du dessous restent montés et gardent leur état. */
export function Stack({root, render, onReady}: {
  root: React.ReactNode; render: (route: Route) => React.ReactNode; onReady?: (nav: Nav) => void;
}) {
  const [stack, setStack] = useState<Route[]>([]);
  const counter = useRef(0);
  const nav = useRef<Nav>({
    push: (name, params) => setStack(s => [...s, {name, params, key: String(++counter.current)}]),
    back: () => setStack(s => s.slice(0, -1)),
  }).current;

  useEffect(() => {
    onReady?.(nav);
  }, [nav, onReady]);
  useEffect(() => {
    const sub = BackHandler.addEventListener('hardwareBackPress', () => {
      if (!stack.length) {
        return false;
      }
      nav.back();
      return true;
    });
    return () => sub.remove();
  }, [stack.length, nav]);

  return (
    <NavContext.Provider value={nav}>
      <View style={{flex: 1}}>
        <View style={{flex: 1, display: stack.length > 1 ? 'none' : 'flex'}}>{root}</View>
        {stack.map((r, i) => (
          <Layer key={r.key} active={i === stack.length - 1} hidden={i < stack.length - 2}>{render(r)}</Layer>
        ))}
      </View>
    </NavContext.Provider>
  );
}
