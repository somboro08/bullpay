import React, {useCallback, useEffect, useRef, useState} from 'react';
import {
  Animated,
  Pressable,
  RefreshControl,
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
  CloseCircle,
  DocumentText,
  FingerScan,
  Notification,
  SearchNormal1,
  ShieldTick,
  TickCircle,
  Timer1,
  Wallet3,
} from 'iconsax-react-native';
import {fetchCustomerActivity, registerDevice} from './api';
import {ConfirmPaymentModal} from './components/ConfirmPaymentModal';
import {colors, radius} from './theme';
import {ActivityItem, PaymentStatus} from './types';

type Tab = 'activity' | 'request';
type Filter = 'ALL' | PaymentStatus;

const STATUS_LABEL: Record<PaymentStatus, string> = {
  PENDING: 'En attente',
  APPROVED: 'Confirmé',
  REJECTED: 'Refusé',
  EXPIRED: 'Expiré',
};

/**
 * Interface React Native Bullpay :
 *   - Onglet Activité : fil en temps réel, filtres par statut, recherche, confirmation flottante à 2 chiffres + biométrie
 *   - Onglet Appareil : enregistrement FCM, notifications heads-up, verrou biométrique
 */
export default function App() {
  const [tab, setTab] = useState<Tab>('activity');
  const [customerRef, setCustomerRef] = useState('+2290102030405');
  const [instantModal, setInstantModal] = useState(true);
  const [biometricLock, setBiometricLock] = useState(true);
  const [syncText, setSyncText] = useState('Tout est synchronisé');
  const [loading, setLoading] = useState(false);

  // Activity state
  const [items, setItems] = useState<ActivityItem[]>([]);
  const [filter, setFilter] = useState<Filter>('ALL');
  const [search, setSearch] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [selectedPayment, setSelectedPayment] = useState<ActivityItem | null>(null);

  const btnScale = useRef(new Animated.Value(1)).current;

  const loadActivity = useCallback(async () => {
    try {
      const data = await fetchCustomerActivity(customerRef, filter);
      setItems(data);
      const pendingCount = data.filter(i => i.status === 'PENDING').length;
      setSyncText(
        pendingCount > 0
          ? `${pendingCount} paiement(s) en attente de validation`
          : 'Tout est synchronisé',
      );
    } catch {
      setSyncText('Hors ligne — tirez pour actualiser');
    }
  }, [customerRef, filter]);

  useEffect(() => {
    loadActivity();
    const timer = setInterval(loadActivity, 4000);
    return () => clearInterval(timer);
  }, [loadActivity]);

  async function onRefresh() {
    setRefreshing(true);
    await loadActivity();
    setRefreshing(false);
  }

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
      await registerDevice(customerRef, 'remplacer_par_token_fcm_reel');
      setSyncText(`Appareil actif · ${customerRef.trim()}`);
      await loadActivity();
    } catch {
      setSyncText('Hors ligne — réessayez plus tard');
    } finally {
      setLoading(false);
    }
  }

  const filteredItems = items.filter(item => {
    const q = search.trim().toLowerCase();
    if (!q) return true;
    return (
      item.merchant_name.toLowerCase().includes(q) ||
      item.description.toLowerCase().includes(q) ||
      item.id.toLowerCase().includes(q)
    );
  });

  const pendingItem = items.find(i => i.status === 'PENDING');

  return (
    <SafeAreaView style={styles.safe}>
      <StatusBar barStyle="light-content" backgroundColor={colors.bg} />

      <ScrollView
        contentContainerStyle={styles.scroll}
        showsVerticalScrollIndicator={false}
        refreshControl={
          <RefreshControl
            refreshing={refreshing}
            onRefresh={onRefresh}
            tintColor={colors.yellow}
          />
        }>
        {tab === 'activity' ? (
          <View style={{gap: 14}}>
            <View style={styles.header}>
              <Text style={styles.title}>Bullpay</Text>
              <View style={styles.headerIcons}>
                <Wallet3 size={22} color={colors.yellow} variant="Bold" />
              </View>
            </View>

            {pendingItem && (
              <Pressable
                style={styles.pendingBanner}
                onPress={() => setSelectedPayment(pendingItem)}>
                <View style={styles.badgeSm}>
                  <Timer1 size={20} color={colors.yellow} variant="Bold" />
                </View>
                <View style={{flex: 1}}>
                  <Text style={styles.pendingTitle}>Validation requise</Text>
                  <Text style={styles.accountSub}>
                    {pendingItem.merchant_name} ·{' '}
                    {pendingItem.amount_minor.toLocaleString('fr-FR')} {pendingItem.currency}
                  </Text>
                </View>
                <View style={styles.miniPillBtn}>
                  <Text style={styles.miniPillText}>Valider</Text>
                </View>
              </Pressable>
            )}

            <View style={styles.inputCapsule}>
              <SearchNormal1 size={18} color={colors.textMuted} variant="Bold" />
              <TextInput
                style={styles.input}
                value={search}
                onChangeText={setSearch}
                placeholder="Rechercher un marchand…"
                placeholderTextColor={colors.textMuted}
              />
            </View>

            <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.filterRow}>
              {(['ALL', 'PENDING', 'APPROVED', 'REJECTED', 'EXPIRED'] as Filter[]).map(st => (
                <Pressable
                  key={st}
                  style={[styles.filterChip, filter === st && styles.filterChipActive]}
                  onPress={() => setFilter(st)}>
                  <Text style={[styles.filterChipText, filter === st && {color: colors.yellowInk}]}>
                    {st === 'ALL' ? 'Tout' : STATUS_LABEL[st]}
                  </Text>
                </Pressable>
              ))}
            </ScrollView>

            {filteredItems.length === 0 ? (
              <View style={styles.emptyWrap}>
                <View style={styles.badgeLg}>
                  <Wallet3 size={34} color={colors.yellow} variant="Bold" />
                </View>
                <Text style={styles.emptyTitle}>Aucun paiement affiché</Text>
                <Text style={styles.emptySub}>
                  Les demandes envoyées vers {customerRef} apparaîtront ici.
                </Text>
                <Pressable style={styles.pillBtn} onPress={() => setTab('request')}>
                  <Text style={styles.pillBtnText}>Configurer mon appareil</Text>
                </Pressable>
              </View>
            ) : (
              <View style={{gap: 10}}>
                {filteredItems.map(item => (
                  <Pressable
                    key={item.id}
                    style={styles.activityCard}
                    onPress={() => item.status === 'PENDING' && setSelectedPayment(item)}>
                    <View style={styles.badgeSm}>
                      {item.status === 'APPROVED' ? (
                        <TickCircle size={20} color={colors.success} variant="Bold" />
                      ) : item.status === 'PENDING' ? (
                        <Timer1 size={20} color={colors.yellow} variant="Bold" />
                      ) : (
                        <CloseCircle size={20} color={colors.danger} variant="Bold" />
                      )}
                    </View>
                    <View style={{flex: 1}}>
                      <Text style={styles.settingTitle}>{item.merchant_name}</Text>
                      <Text style={styles.accountSub}>{item.description}</Text>
                    </View>
                    <View style={{alignItems: 'flex-end'}}>
                      <Text style={styles.amountText}>
                        {item.amount_minor.toLocaleString('fr-FR')} {item.currency}
                      </Text>
                      <Text
                        style={[
                          styles.statusTag,
                          {
                            color:
                              item.status === 'APPROVED'
                                ? colors.success
                                : item.status === 'PENDING'
                                  ? colors.yellowText
                                  : colors.danger,
                          },
                        ]}>
                        {STATUS_LABEL[item.status]}
                      </Text>
                    </View>
                  </Pressable>
                ))}
              </View>
            )}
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
                <Text style={styles.settingTitle}>Notifications heads-up</Text>
                <Text style={styles.accountSub}>Validation flottante par-dessus vos apps</Text>
              </View>
              <Switch
                value={instantModal}
                onValueChange={setInstantModal}
                trackColor={{false: '#2B2B2E', true: colors.yellow}}
                thumbColor={instantModal ? colors.yellowInk : '#A1A1A6'}
              />
            </View>

            <View style={styles.settingRow}>
              <View style={styles.badgeSm}>
                <FingerScan size={20} color={colors.yellow} variant="Bold" />
              </View>
              <View style={{flex: 1}}>
                <Text style={styles.settingTitle}>Validation biométrique</Text>
                <Text style={styles.accountSub}>Empreinte / Face ID par défaut</Text>
              </View>
              <Switch
                value={biometricLock}
                onValueChange={setBiometricLock}
                trackColor={{false: '#2B2B2E', true: colors.yellow}}
                thumbColor={biometricLock ? colors.yellowInk : '#A1A1A6'}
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
            <Pressable style={styles.settingRow} onPress={() => setTab('activity')}>
              <View style={styles.badgeSm}>
                <DocumentText size={20} color={colors.yellow} variant="Bold" />
              </View>
              <View style={{flex: 1}}>
                <Text style={styles.settingTitle}>Journal d’activité ({items.length})</Text>
                <Text style={styles.accountSub}>Paiements, confirmations, expirations</Text>
              </View>
            </Pressable>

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

      <ConfirmPaymentModal
        payment={selectedPayment}
        biometricEnabled={biometricLock}
        onClose={() => setSelectedPayment(null)}
        onResolved={loadActivity}
      />

      {/* Barre de statut synchronisée */}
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
  header: {flexDirection: 'row', alignItems: 'center', justifyContent: 'space-between', marginBottom: 4},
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

  pendingBanner: {
    backgroundColor: colors.yellowTint,
    borderWidth: 1,
    borderColor: colors.yellow,
    borderRadius: radius.lg,
    padding: 12,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  pendingTitle: {color: colors.yellow, fontSize: 14, fontWeight: '700'},
  miniPillBtn: {
    backgroundColor: colors.yellow,
    borderRadius: radius.pill,
    paddingHorizontal: 14,
    paddingVertical: 8,
  },
  miniPillText: {color: colors.yellowInk, fontSize: 12.5, fontWeight: '700'},

  filterRow: {gap: 8, paddingVertical: 2},
  filterChip: {
    backgroundColor: colors.surface,
    borderRadius: radius.pill,
    paddingHorizontal: 14,
    paddingVertical: 8,
  },
  filterChipActive: {backgroundColor: colors.yellow},
  filterChipText: {color: colors.textSecondary, fontSize: 12.5, fontWeight: '700'},

  activityCard: {
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    padding: 14,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  amountText: {color: colors.text, fontSize: 14.5, fontWeight: '700', fontVariant: ['tabular-nums']},
  statusTag: {fontSize: 11.5, fontWeight: '700', marginTop: 2},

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
  settingTitle: {color: colors.text, fontSize: 15, fontWeight: '700'},

  sectionYellow: {color: colors.yellowText, fontSize: 12.5, fontWeight: '700', marginTop: 6},
  inputCapsule: {
    backgroundColor: colors.surface,
    borderRadius: 18,
    height: 50,
    paddingHorizontal: 16,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
  },
  input: {flex: 1, color: colors.text, fontSize: 14.5, fontVariant: ['tabular-nums']},

  pillBtn: {
    backgroundColor: colors.yellow,
    borderRadius: radius.pill,
    height: 52,
    paddingHorizontal: 30,
    alignItems: 'center',
    justifyContent: 'center',
  },
  pillBtnText: {color: colors.yellowInk, fontSize: 15, fontWeight: '700'},

  emptyWrap: {flex: 1, alignItems: 'center', justifyContent: 'center', paddingTop: 64, gap: 10},
  emptyTitle: {color: colors.text, fontSize: 19, fontWeight: '700'},
  emptySub: {color: colors.textMuted, fontSize: 13.5, marginBottom: 12, textAlign: 'center'},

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
