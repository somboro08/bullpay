import React, {useCallback, useEffect, useRef, useState} from 'react';
import {Animated, Linking, Pressable, SafeAreaView, StatusBar, StyleSheet, View} from 'react-native';
import {
  Card as CardIcon, HambergerMenu, Home2, InfoCircle, LogoutCurve, Notification, SecuritySafe, Shop, User,
} from 'iconsax-react-native';
import {SessionProvider, useSession} from './core/session';
import {Layer, Stack, useNav} from './nav/navigator';
import {CreatePin, Offline, ProfileStep, SignIn, Splash, Unlock} from './screens/auth';
import {AllPending, HomeTab, PaymentDetail} from './screens/home';
import {PayTab} from './screens/pay';
import {RequestSheet} from './screens/request';
import {Account, Help, Notifications, Security} from './screens/settings';
import {CatalogDetail, LinkDetail, NewCatalog, NewLink, NewProduct, ProductDetail, StudioTab} from './screens/studio';
import {Header, IconButton, Row, Txt} from './ui/kit';
import {icon, radius, space, usePalette} from './ui/theme';

const tabs = [
  {key: 'home', label: 'Accueil', icon: Home2},
  {key: 'pay', label: 'Paiement', icon: CardIcon},
  {key: 'studio', label: 'Studio', icon: Shop},
] as const;
type TabKey = (typeof tabs)[number]['key'];

function Drawer({onClose}: {onClose: () => void}) {
  const c = usePalette();
  const nav = useNav();
  const {user, signOut} = useSession();
  const v = useRef(new Animated.Value(0)).current;
  useEffect(() => {
    Animated.timing(v, {toValue: 1, duration: 220, useNativeDriver: true}).start();
  }, [v]);
  const close = () => Animated.timing(v, {toValue: 0, duration: 160, useNativeDriver: true}).start(onClose);
  const go = (name: string) => {
    onClose();
    nav.push(name);
  };
  return (
    <View style={StyleSheet.absoluteFill}>
      <Animated.View style={[StyleSheet.absoluteFill, {backgroundColor: c.scrim, opacity: v}]}>
        <Pressable accessibilityLabel="Fermer le menu" style={{flex: 1}} onPress={close} />
      </Animated.View>
      <Animated.View style={{width: '86%', maxWidth: 380, flex: 1, backgroundColor: c.bg,
        transform: [{translateX: v.interpolate({inputRange: [0, 1], outputRange: [-380, 0]})}]}}>
        <View style={{padding: space.lg, gap: space.xs, backgroundColor: c.primary}}>
          <Txt kind="heading" color={c.onPrimary}>{user?.first_name} {user?.last_name}</Txt>
          <Txt color={c.onPrimary}>{user?.phone}</Txt>
        </View>
        <Row icon={User} title="Mon compte" onPress={() => go('account')} />
        <Row icon={SecuritySafe} title="Sécurité" onPress={() => go('security')} />
        <Row icon={Notification} title="Notifications" onPress={() => go('notifications')} />
        <Row icon={InfoCircle} title="Aide" onPress={() => go('help')} />
        <Row icon={LogoutCurve} tone="danger" title="Se déconnecter" onPress={signOut} />
      </Animated.View>
    </View>
  );
}

function Tabs({open}: {open: (id: string) => void}) {
  const c = usePalette();
  const [tab, setTab] = useState<TabKey>('home');
  const [seen, setSeen] = useState<TabKey[]>(['home']);
  const [menu, setMenu] = useState(false);
  const select = (key: TabKey) => {
    setTab(key);
    setSeen(s => (s.includes(key) ? s : [...s, key]));
  };
  return (
    <View style={{flex: 1, backgroundColor: c.canvas}}>
      <Header title={tab === 'home' ? 'BullPay' : tabs.find(t => t.key === tab)!.label}
        left={<IconButton icon={HambergerMenu} label="Ouvrir le menu" onPress={() => setMenu(true)} />} />
      <View style={{flex: 1}}>
        {tabs.filter(t => seen.includes(t.key)).map(t => (
          <Layer key={t.key} active={t.key === tab} hidden={false} slide={0}>
            {t.key === 'home' ? <HomeTab open={open} /> : t.key === 'pay' ? <PayTab /> : <StudioTab focused={tab === 'studio'} />}
          </Layer>
        ))}
      </View>
      <View accessibilityRole="tablist" style={{flexDirection: 'row', backgroundColor: c.bg, borderTopWidth: 1, borderTopColor: c.line, paddingVertical: space.xs}}>
        {tabs.map(t => {
          const on = t.key === tab;
          return (
            <Pressable key={t.key} accessibilityRole="tab" accessibilityState={{selected: on}} onPress={() => select(t.key)}
              style={{flex: 1, alignItems: 'center', minHeight: 70, justifyContent: 'center'}}>
              <View style={{paddingHorizontal: space.lg, paddingVertical: space.xs, borderRadius: radius.pill, backgroundColor: on ? c.tint : 'transparent'}}>
                <t.icon size={icon.md} color={on ? c.primary : c.soft} variant="Bold" />
              </View>
              <Txt kind="small" color={on ? c.text : c.soft}>{t.label}</Txt>
            </Pressable>
          );
        })}
      </View>
      {menu ? <Drawer onClose={() => setMenu(false)} /> : null}
    </View>
  );
}

/** bullpay://pay/{id} ou https://…/p/{id} */
const paymentIdFrom = (url: string | null) => url?.match(/(?:\/\/pay\/|\/p\/)(pay_[A-Za-z0-9_-]+)/)?.[1];

function Root() {
  const c = usePalette();
  const {phase} = useSession();
  const [request, setRequest] = useState<string>();

  const receive = useCallback((url: string | null) => {
    const id = paymentIdFrom(url);
    if (id) {
      setRequest(id);
    }
  }, []);
  useEffect(() => {
    Linking.getInitialURL().then(receive);
    const sub = Linking.addEventListener('url', e => receive(e.url));
    return () => sub.remove();
  }, [receive]);

  const screen = () => {
    switch (phase) {
      case 'loading': return <Splash />;
      case 'offline': return <Offline />;
      case 'signedOut': return <SignIn />;
      case 'needProfile': return <ProfileStep />;
      case 'needPin': return <CreatePin />;
      case 'locked': return <Unlock />;
      default:
        return (
          <Stack root={<Tabs open={setRequest} />} render={r => {
            const p = r.params ?? {};
            switch (r.name) {
              case 'pending': return <AllPending open={setRequest} />;
              case 'payment': return <PaymentDetail id={p.id} />;
              case 'account': return <Account />;
              case 'security': return <Security />;
              case 'notifications': return <Notifications />;
              case 'help': return <Help />;
              case 'newLink': return <NewLink />;
              case 'link': return <LinkDetail code={p.code} />;
              case 'newCatalog': return <NewCatalog />;
              case 'catalog': return <CatalogDetail id={p.id} />;
              case 'newProduct': return <NewProduct catalog={p.catalog} />;
              case 'product': return <ProductDetail catalog={p.catalog} id={p.id} />;
              default: return null;
            }
          }} />
        );
    }
  };
  return (
    <SafeAreaView style={{flex: 1, backgroundColor: c.bg}}>
      <StatusBar barStyle={c.dark ? 'light-content' : 'dark-content'} backgroundColor={c.bg} />
      {screen()}
      {phase === 'ready' && request ? <RequestSheet key={request} id={request} onClose={() => setRequest(undefined)} /> : null}
    </SafeAreaView>
  );
}

export default function App() {
  return (
    <SessionProvider>
      <Root />
    </SessionProvider>
  );
}
