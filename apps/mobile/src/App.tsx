import React, {useRef, useState} from 'react';
import {
  Animated,
  Pressable,
  SafeAreaView,
  ScrollView,
  StatusBar,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  View,
} from 'react-native';
import {
  AddSquare,
  Call,
  CloudConnection,
  DocumentText,
  Notification,
  SearchNormal1,
  ShieldTick,
  Wallet3,
} from 'iconsax-react-native';
import {colors, radius} from './theme';

const API_BASE_URL = 'http://10.0.2.2:8080';

type Tab = 'activity' | 'request';

/**
 * Interface React Native Bullpay alignée sur le design system de référence :
 *   - Fond noir-gris mat #0D0D0D, surfaces/champs #1A1A1C sans bordures lourdes
 *   - Badges circulaires #332908 + icônes Iconsax Bold jaunes
 *   - Boutons full-pill #FFC107, barre de sync verte #0F2D1D
 *   - Bottom navigation avec pill active #332908
 */
export default function App() {
  const [tab, setTab] = useState<Tab>('request');
  const [customerRef, setCustomerRef] = useState('+2290102030405');
  const [instantModal, setInstantModal] = useState(true);
  const [syncText, setSyncText] = useState('Tout est synchronisé');
  const [loading, setLoading] = useState(false);

  const btnScale = useRef(new Animated.Value(1)).current;

  function onPressIn() {
    Animated.spring(btnScale, {toValue: 0.97, useNativeDriver: true, speed: 40}).start();
  }
  function onPressOut() {
    Animated.spring(btnScale, {toValue: 1, useNativeDriver: true, speed: 30}).start();
  }

  async function registerDemoDevice() {
    setLoading(true);
    setSyncText('Activation en cours…');
    try {
      const res = await fetch(`${API_BASE_URL}/v1/devices/register`, {
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({
          customer_ref: customerRef.trim(),
          platform: 'android',
          push_token: 'remplacer_par_token_fcm_reel',
        }),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      setSyncText(`Appareil actif · ${customerRef.trim()}`);
    } catch {
      setSyncText('Hors ligne — réessayez plus tard');
    } finally {
      setLoading(false);
    }
  }

  return (
    <SafeAreaView style={styles.safe}>
      <StatusBar barStyle="light-content" backgroundColor={colors.bg} />

      <ScrollView contentContainerStyle={styles.scroll} showsVerticalScrollIndicator={false}>
        {tab === 'activity' ? (
          <View style={{gap: 18}}>
            <View style={styles.header}>
              <Text style={styles.title}>Bullpay</Text>
              <View style={styles.headerIcons}>
                <SearchNormal1 size={20} color={colors.text} variant="Bold" />
                <Wallet3 size={20} color={colors.text} variant="Bold" />
              </View>
            </View>

            <View style={styles.emptyWrap}>
              <View style={styles.badgeLg}>
                <Wallet3 size={34} color={colors.yellow} variant="Bold" />
              </View>
              <Text style={styles.emptyTitle}>Aucun paiement ce jour</Text>
              <Text style={styles.emptySub}>Les transactions validées apparaîtront ici.</Text>
              <Pressable style={styles.pillBtn} onPress={() => setTab('request')}>
                <Text style={styles.pillBtnText}>Activer les alertes</Text>
              </Pressable>
            </View>
          </View>
        ) : (
          <View style={{gap: 16}}>
            <View style={styles.header}>
              <Text style={styles.title}>Mon appareil</Text>
            </View>

            <View style={styles.accountCard}>
              <View style={styles.badgeSm}>
                <ShieldTick size={20} color={colors.yellow} variant="Bold" />
              </View>
              <View style={{flex: 1}}>
                <Text style={styles.accountTitle}>Bullpay Mobile</Text>
                <Text style={styles.accountSub}>Modal natif sécurisé · Vérifié</Text>
              </View>
            </View>

            <View style={styles.settingRow}>
              <View style={styles.badgeSm}>
                <Notification size={20} color={colors.yellow} variant="Bold" />
              </View>
              <View style={{flex: 1}}>
                <Text style={styles.settingTitle}>Notifications</Text>
                <Text style={styles.accountSub}>Validation flottante par-dessus vos apps</Text>
              </View>
              <Switch
                value={instantModal}
                onValueChange={setInstantModal}
                trackColor={{false: '#2B2B2E', true: colors.yellow}}
                thumbColor={instantModal ? colors.yellowInk : '#A1A1A6'}
              />
            </View>

            <Text style={styles.sectionYellow}>Numéro vérifié</Text>
            <View style={styles.inputCapsule}>
              <Call size={18} color={colors.textMuted} variant="Bold" />
              <TextInput
                style={styles.input}
                value={customerRef}
                onChangeText={setCustomerRef}
                placeholder="+229 01 02 03 04"
                placeholderTextColor={colors.textMuted}
                keyboardType="phone-pad"
              />
            </View>

            <Text style={styles.sectionYellow}>Journal</Text>
            <View style={styles.settingRow}>
              <View style={styles.badgeSm}>
                <DocumentText size={20} color={colors.yellow} variant="Bold" />
              </View>
              <View style={{flex: 1}}>
                <Text style={styles.settingTitle}>Journal d’activité</Text>
                <Text style={styles.accountSub}>Paiements, confirmations, clés SDK</Text>
              </View>
            </View>

            <Animated.View style={{transform: [{scale: btnScale}], marginTop: 8}}>
              <Pressable
                style={[styles.pillBtn, {width: '100%'}, loading && {opacity: 0.7}]}
                onPressIn={onPressIn}
                onPressOut={onPressOut}
                onPress={registerDemoDevice}
                disabled={loading}>
                <Text style={styles.pillBtnText}>
                  {loading ? 'Activation…' : 'Activer sur cet appareil'}
                </Text>
              </Pressable>
            </Animated.View>
          </View>
        )}
      </ScrollView>

      {/* Barre de statut synchronisée (signature visuelle) */}
      <View style={styles.syncBar}>
        <CloudConnection size={16} color={colors.success} variant="Bold" />
        <Text style={styles.syncText}>{syncText}</Text>
      </View>

      {/* Bottom navigation avec pill active #332908 */}
      <View style={styles.bottomNav}>
        <Pressable style={styles.navItem} onPress={() => setTab('activity')}>
          <View style={[styles.navPill, tab === 'activity' && styles.navPillActive]}>
            <SearchNormal1
              size={18}
              color={tab === 'activity' ? colors.text : colors.textMuted}
              variant="Bold"
            />
          </View>
          <Text style={[styles.navLabel, tab === 'activity' && {color: colors.text}]}>
            Activité
          </Text>
        </Pressable>

        <Pressable style={styles.navItem} onPress={() => setTab('request')}>
          <View style={[styles.navPill, tab === 'request' && styles.navPillActive]}>
            <AddSquare
              size={18}
              color={tab === 'request' ? colors.text : colors.textMuted}
              variant="Bold"
            />
          </View>
          <Text style={[styles.navLabel, tab === 'request' && {color: colors.text}]}>
            Appareil
          </Text>
        </Pressable>
      </View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  safe: {flex: 1, backgroundColor: colors.bg},
  scroll: {flexGrow: 1, paddingHorizontal: 18, paddingTop: 14, paddingBottom: 24},
  header: {flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', marginBottom: 6},
  title: {color: colors.text, fontSize: 24, fontWeight: '700', letterSpacing: -0.4},
  headerIcons: {flexDirection: 'row', gap: 16},

  badgeSm: {
    width: 44,
    height: 44,
    borderRadius: 22,
    backgroundColor: colors.yellowBadge,
    alignItems: 'center',
    justifyContent: 'center',
  },
  badgeLg: {
    width: 76,
    height: 76,
    borderRadius: 38,
    backgroundColor: colors.yellowBadge,
    alignItems: 'center',
    justifyContent: 'center',
    marginBottom: 8,
  },

  accountCard: {
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    padding: 14,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  accountTitle: {color: colors.text, fontSize: 15, fontWeight: '700'},
  accountSub: {color: colors.textMuted, fontSize: 12, marginTop: 2},

  settingRow: {flexDirection: 'row', alignItems: 'center', gap: 14, paddingVertical: 6},
  settingTitle: {color: colors.text, fontSize: 15.5, fontWeight: '700'},

  sectionYellow: {color: colors.yellowText, fontSize: 12.5, fontWeight: '700', marginTop: 6},
  inputCapsule: {
    backgroundColor: colors.surface,
    borderRadius: 18,
    height: 54,
    paddingHorizontal: 16,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  input: {flex: 1, color: colors.text, fontSize: 15, fontVariant: ['tabular-nums']},

  pillBtn: {
    backgroundColor: colors.yellow,
    borderRadius: radius.pill,
    height: 54,
    paddingHorizontal: 30,
    alignItems: 'center',
    justifyContent: 'center',
  },
  pillBtnText: {color: colors.yellowInk, fontSize: 15, fontWeight: '700'},

  emptyWrap: {flex: 1, alignItems: 'center', justifyContent: 'center', paddingTop: 96, gap: 10},
  emptyTitle: {color: colors.text, fontSize: 20, fontWeight: '700'},
  emptySub: {color: colors.textMuted, fontSize: 13.5, marginBottom: 14},

  syncBar: {
    height: 38,
    backgroundColor: colors.successBg,
    paddingHorizontal: 18,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 9,
  },
  syncText: {color: colors.success, fontSize: 12.5, fontWeight: '600'},

  bottomNav: {
    height: 68,
    backgroundColor: colors.bg,
    borderTopWidth: 1,
    borderTopColor: 'rgba(255,255,255,0.06)',
    flexDirection: 'row',
  },
  navItem: {flex: 1, alignItems: 'center', justifyContent: 'center', gap: 4},
  navPill: {width: 56, height: 28, borderRadius: 14, alignItems: 'center', justifyContent: 'center'},
  navPillActive: {backgroundColor: colors.yellowBadge},
  navLabel: {color: colors.textMuted, fontSize: 12, fontWeight: '600'},
});
