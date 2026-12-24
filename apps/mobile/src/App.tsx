import React, {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {
  ActivityIndicator,
  Animated,
  Modal,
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
  LogoutCurve,
  Notification,
  SearchNormal1,
  Setting2,
  ShieldTick,
  TickCircle,
  Timer1,
  Wallet3,
} from 'iconsax-react-native';
import {
  checkBackendHealth,
  fetchCustomerActivity,
  registerDevice,
  setApiBaseUrl,
} from './api';
import {ConfirmPaymentModal} from './components/ConfirmPaymentModal';
import {
  clearDeviceConfig,
  DEFAULT_API_BASE_URL,
  getStoredConfig,
  launchNativePaymentModal,
  openSystemNotificationSettings,
  requestAndSetupNotifications,
  saveDeviceConfig,
  triggerTestPaymentNotification,
} from './nativeBridge';
import {colors, radius, spacing, typography} from './theme';
import {ActivityItem, PaymentStatus} from './types';

type Tab = 'activity' | 'device';
type Filter = 'ALL' | PaymentStatus;
type OnboardingStep = 'loading' | 'auth' | 'notifications' | 'app';

const STATUS_LABEL: Record<PaymentStatus, string> = {
  PENDING: 'En attente',
  APPROVED: 'Validé',
  REJECTED: 'Refusé',
  EXPIRED: 'Expiré',
};

function formatDate(iso?: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleString('fr-FR', {
    day: '2-digit',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
  });
}

function normalizePhone(raw: string): string {
  return raw.replace(/\s+/g, '').trim();
}

export default function App() {
  const [step, setStep] = useState<OnboardingStep>('loading');
  const [tab, setTab] = useState<Tab>('activity');

  // Auth & device config
  const [customerRef, setCustomerRef] = useState('');
  const [apiUrl, setApiUrl] = useState(DEFAULT_API_BASE_URL);
  const [showServerInput, setShowServerInput] = useState(false);
  const [authError, setAuthError] = useState<string | null>(null);
  const [backendOnline, setBackendOnline] = useState<boolean | null>(null);
  const [notificationsActive, setNotificationsActive] = useState(false);
  const [fcmToken, setFcmToken] = useState('');
  const [hasHardwareKey, setHasHardwareKey] = useState(false);

  // Preferences
  const [biometricLock, setBiometricLock] = useState(true);
  const [syncText, setSyncText] = useState('Connexion au serveur…');
  const [loading, setLoading] = useState(false);

  // Activity & history state
  const [items, setItems] = useState<ActivityItem[]>([]);
  const [filter, setFilter] = useState<Filter>('ALL');
  const [search, setSearch] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [selectedPayment, setSelectedPayment] = useState<ActivityItem | null>(null);
  const [detailItem, setDetailItem] = useState<ActivityItem | null>(null);

  const btnScale = useRef(new Animated.Value(1)).current;

  useEffect(() => {
    let mounted = true;
    (async () => {
      const cfg = await getStoredConfig();
      if (!mounted) return;
      const resolvedUrl = cfg.apiBaseUrl || DEFAULT_API_BASE_URL;
      setApiUrl(resolvedUrl);
      setApiBaseUrl(resolvedUrl);
      setNotificationsActive(cfg.notificationsEnabled);
      setFcmToken(cfg.fcmToken);

      if (cfg.customerRef) {
        setCustomerRef(cfg.customerRef);
        setStep(cfg.notificationsEnabled ? 'app' : 'notifications');
      } else {
        setStep('auth');
      }
    })();
    return () => {
      mounted = false;
    };
  }, []);

  const loadActivity = useCallback(async () => {
    const cleanPhone = normalizePhone(customerRef);
    if (!cleanPhone) return;
    try {
      const data = await fetchCustomerActivity(cleanPhone, filter);
      setItems(data);
      setBackendOnline(true);
      const pendingCount = data.filter(i => i.status === 'PENDING').length;
      setSyncText(
        pendingCount > 0
          ? `${pendingCount} paiement(s) en attente de validation`
          : `Connecté · ${cleanPhone}`,
      );
    } catch {
      setBackendOnline(false);
      setSyncText('Serveur inaccessible — tirez pour actualiser');
    }
  }, [customerRef, filter]);

  useEffect(() => {
    if (step !== 'app') return;
    loadActivity();
    const timer = setInterval(loadActivity, 4000);
    return () => clearInterval(timer);
  }, [step, loadActivity]);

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

  async function handleTestBackend(urlToTest = apiUrl) {
    setLoading(true);
    const ok = await checkBackendHealth(urlToTest);
    setBackendOnline(ok);
    setLoading(false);
    return ok;
  }

  async function handleContinueAuth() {
    const cleanPhone = normalizePhone(customerRef);
    if (cleanPhone.length < 8) {
      setAuthError('Saisissez un numéro de téléphone valide (ex: +2290102030405).');
      return;
    }
    setAuthError(null);
    setLoading(true);
    const cleanUrl = apiUrl.trim().replace(/\/+$/, '') || DEFAULT_API_BASE_URL;
    setApiBaseUrl(cleanUrl);
    await saveDeviceConfig(cleanPhone, cleanUrl);
    setCustomerRef(cleanPhone);
    setApiUrl(cleanUrl);
    const ok = await checkBackendHealth(cleanUrl);
    setBackendOnline(ok);
    setLoading(false);

    if (notificationsActive) {
      await handleActivateNotifications(true);
    } else {
      setStep('notifications');
    }
  }

  async function handleActivateNotifications(moveToApp = true) {
    const cleanPhone = normalizePhone(customerRef);
    setLoading(true);
    setAuthError(null);
    try {
      const {granted, fcmToken: token, publicKeyPem} = await requestAndSetupNotifications();
      setNotificationsActive(granted);
      if (token) setFcmToken(token);
      if (publicKeyPem) setHasHardwareKey(true);

      await saveDeviceConfig(cleanPhone, apiUrl);
      setApiBaseUrl(apiUrl);

      if (cleanPhone && token) {
        try {
          await registerDevice(cleanPhone, token, publicKeyPem || undefined, 'android');
          setBackendOnline(true);
          setSyncText(`Appareil actif · ${cleanPhone}`);
        } catch {
          setBackendOnline(false);
          setSyncText('Notifications actives · Serveur hors ligne');
        }
      }

      if (moveToApp) {
        setStep('app');
      }
    } catch {
      setAuthError('Impossible de configurer les notifications sur cet appareil.');
    } finally {
      setLoading(false);
    }
  }

  async function handleLogout() {
    await clearDeviceConfig();
    setCustomerRef('');
    setItems([]);
    setStep('auth');
  }

  async function handleOpenPendingPayment(item: ActivityItem) {
    const launched = await launchNativePaymentModal(
      item.id,
      item.merchant_name,
      item.description,
      item.amount_minor,
      item.currency,
      item.require_digits_match,
    );
    if (!launched) {
      setSelectedPayment(item);
    }
  }

  const filteredItems = useMemo(() => {
    const q = search.trim().toLowerCase();
    return items.filter(item => {
      if (!q) return true;
      return (
        item.merchant_name.toLowerCase().includes(q) ||
        item.description.toLowerCase().includes(q) ||
        item.id.toLowerCase().includes(q)
      );
    });
  }, [items, search]);

  const approvedStats = useMemo(() => {
    const approved = items.filter(i => i.status === 'APPROVED');
    const total = approved.reduce((sum, i) => sum + i.amount_minor, 0);
    const currency = approved[0]?.currency ?? 'XOF';
    return {count: approved.length, total, currency};
  }, [items]);

  const pendingItem = items.find(i => i.status === 'PENDING');

  if (step === 'loading') {
    return (
      <SafeAreaView style={styles.safe}>
        <StatusBar barStyle="light-content" backgroundColor={colors.bgCanvas} translucent={false} />
        <View style={styles.centerScreen}>
          <ActivityIndicator size="large" color={colors.accentPrimary} />
        </View>
      </SafeAreaView>
    );
  }

  if (step === 'auth') {
    return (
      <SafeAreaView style={styles.safe}>
        <StatusBar barStyle="light-content" backgroundColor={colors.bgCanvas} translucent={false} />
        <ScrollView contentContainerStyle={styles.onboardingScroll} keyboardShouldPersistTaps="handled">
          <View style={styles.badgeLg}>
            <Wallet3 size={34} color={colors.accentPrimary} variant="Bold" />
          </View>
          <Text style={styles.onboardingTitle}>Bienvenue sur Bullpay</Text>
          <Text style={styles.onboardingSub}>
            Identifiez-vous avec votre numéro de téléphone pour recevoir et valider vos paiements
            instantanés par notification.
          </Text>

          <View style={styles.cardBlock}>
            <Text style={styles.sectionAccent}>Numéro de téléphone</Text>
            <View style={styles.inputCapsule}>
              <Call size={18} color={colors.accentPrimary} variant="Bold" />
              <TextInput
                style={styles.input}
                value={customerRef}
                onChangeText={t => {
                  setCustomerRef(t);
                  setAuthError(null);
                }}
                placeholder="+229 01 02 03 04 05"
                placeholderTextColor={colors.textMuted}
                keyboardType="phone-pad"
                autoCapitalize="none"
              />
            </View>

            <Pressable
              style={styles.inlineLink}
              onPress={() => setShowServerInput(prev => !prev)}>
              <Setting2 size={16} color={colors.accentSecondary} variant="Bold" />
              <Text style={styles.inlineLinkText}>
                {showServerInput ? 'Masquer le serveur backend' : 'Configurer le serveur backend'}
              </Text>
            </Pressable>

            {showServerInput && (
              <View style={{gap: spacing.buttonGap}}>
                <View style={styles.inputCapsule}>
                  <CloudConnection size={18} color={colors.textSecondary} variant="Bold" />
                  <TextInput
                    style={styles.input}
                    value={apiUrl}
                    onChangeText={setApiUrl}
                    placeholder="http://10.0.2.2:8080"
                    placeholderTextColor={colors.textMuted}
                    autoCapitalize="none"
                    autoCorrect={false}
                  />
                </View>
                <Pressable style={styles.secondaryBtn} onPress={() => handleTestBackend(apiUrl)}>
                  <Text style={styles.secondaryBtnText}>
                    {backendOnline === true
                      ? 'Serveur connecté (/healthz OK)'
                      : backendOnline === false
                        ? 'Serveur inaccessible — Retester'
                        : 'Tester la connexion'}
                  </Text>
                </Pressable>
              </View>
            )}

            {authError && <Text style={styles.errorText}>{authError}</Text>}
          </View>

          <Pressable
            style={[styles.pillBtn, {width: '100%'}, loading && {opacity: 0.7}]}
            onPress={handleContinueAuth}
            disabled={loading}>
            <Text style={styles.pillBtnText}>
              {loading ? 'Connexion…' : 'Continuer'}
            </Text>
          </Pressable>
        </ScrollView>
      </SafeAreaView>
    );
  }

  if (step === 'notifications') {
    return (
      <SafeAreaView style={styles.safe}>
        <StatusBar barStyle="light-content" backgroundColor={colors.bgCanvas} translucent={false} />
        <ScrollView contentContainerStyle={styles.onboardingScroll}>
          <View style={styles.badgeLg}>
            <Notification size={34} color={colors.accentPrimary} variant="Bold" />
          </View>
          <Text style={styles.onboardingTitle}>Activer les notifications</Text>
          <Text style={styles.onboardingSub}>
            Bullpay fonctionne grâce aux notifications haute priorité : lorsqu’un marchand demande un
            paiement, une bannière apparaît par-dessus vos applications et ouvre le modal sécurisé.
          </Text>

          <View style={styles.cardBlock}>
            <View style={styles.featureRow}>
              <ShieldTick size={20} color={colors.accentPrimary} variant="Bold" />
              <Text style={styles.featureText}>
                100 % standard Android (aucune permission intrusive).
              </Text>
            </View>
            <View style={styles.divider} />
            <View style={styles.featureRow}>
              <FingerScan size={20} color={colors.accentPrimary} variant="Bold" />
              <Text style={styles.featureText}>
                Validation par empreinte / Face ID directement au tap.
              </Text>
            </View>
            <View style={styles.divider} />
            <View style={styles.featureRow}>
              <Call size={20} color={colors.accentSecondary} variant="Bold" />
              <Text style={styles.featureText}>Numéro associé : {customerRef}</Text>
            </View>
          </View>

          {authError && <Text style={styles.errorText}>{authError}</Text>}

          <View style={{width: '100%', gap: spacing.buttonGap}}>
            <Pressable
              style={[styles.pillBtn, {width: '100%'}, loading && {opacity: 0.7}]}
              onPress={() => handleActivateNotifications(true)}
              disabled={loading}>
              <Text style={styles.pillBtnText}>
                {loading ? 'Activation…' : 'Activer les notifications'}
              </Text>
            </Pressable>

            <Pressable style={styles.secondaryBtn} onPress={() => setStep('app')}>
              <Text style={styles.secondaryBtnText}>Accéder à l’historique sans activer</Text>
            </Pressable>
          </View>
        </ScrollView>
      </SafeAreaView>
    );
  }

  return (
    <SafeAreaView style={styles.safe}>
      <StatusBar barStyle="light-content" backgroundColor={colors.bgCanvas} translucent={false} />

      {/* App Bar dédiée et protégée de la barre d'état */}
      <View style={styles.appBar}>
        <View style={{flexDirection: 'row', alignItems: 'center', gap: 10}}>
          <View style={styles.appBarLogo}>
            <Wallet3 size={18} color={colors.btnPrimaryFg} variant="Bold" />
          </View>
          <View>
            <Text style={styles.appBarTitle}>Bullpay</Text>
            <Text style={styles.appBarSub}>{customerRef}</Text>
          </View>
        </View>

        <View style={{flexDirection: 'row', alignItems: 'center', gap: 8}}>
          <View
            style={[
              styles.notifBadge,
              {backgroundColor: notificationsActive ? colors.accentPrimarySoft : colors.dangerSoft},
            ]}>
            <Notification
              size={14}
              color={notificationsActive ? colors.accentPrimary : colors.danger}
              variant="Bold"
            />
            <Text
              style={[
                styles.notifBadgeText,
                {color: notificationsActive ? colors.accentPrimary : colors.danger},
              ]}>
              {notificationsActive ? 'Actif' : 'Inactif'}
            </Text>
          </View>
          <Pressable style={styles.iconBtn} onPress={handleLogout}>
            <LogoutCurve size={18} color={colors.textSecondary} variant="Bold" />
          </Pressable>
        </View>
      </View>

      <ScrollView
        contentContainerStyle={styles.scroll}
        showsVerticalScrollIndicator={false}
        refreshControl={
          <RefreshControl
            refreshing={refreshing}
            onRefresh={onRefresh}
            tintColor={colors.accentPrimary}
          />
        }>
        {tab === 'activity' ? (
          <View style={{gap: spacing.sectionGap}}>
            {!notificationsActive && (
              <Pressable
                style={styles.warnBanner}
                onPress={() => handleActivateNotifications(false)}>
                <Notification size={20} color={colors.danger} variant="Bold" />
                <View style={{flex: 1}}>
                  <Text style={styles.warnTitle}>Notifications désactivées</Text>
                  <Text style={styles.accountSub}>
                    Appuyez ici pour recevoir les demandes de paiement en direct.
                  </Text>
                </View>
              </Pressable>
            )}

            {pendingItem && (
              <Pressable
                style={styles.pendingBanner}
                onPress={() => handleOpenPendingPayment(pendingItem)}>
                <View style={styles.badgeSm}>
                  <Timer1 size={20} color={colors.accentPrimary} variant="Bold" />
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

            {/* Résumé de l'historique validé */}
            <View style={styles.summaryCard}>
              <View>
                <Text style={styles.summaryLabel}>Transactions validées</Text>
                <Text style={styles.summaryValue}>
                  {approvedStats.total.toLocaleString('fr-FR')} {approvedStats.currency}
                </Text>
              </View>
              <View style={styles.summaryCountPill}>
                <TickCircle size={16} color={colors.accentPrimary} variant="Bold" />
                <Text style={styles.summaryCountText}>{approvedStats.count} validée(s)</Text>
              </View>
            </View>

            <Pressable
              style={styles.secondaryBtn}
              onPress={async () => {
                const ok = await triggerTestPaymentNotification();
                setSyncText(
                  ok
                    ? 'Notification test envoyée — appuyez dessus dans la barre'
                    : 'Activez les notifications pour tester',
                );
              }}>
              <Text style={styles.secondaryBtnText}>
                Tester une notification de paiement (Simulation)
              </Text>
            </Pressable>

            <View style={{gap: spacing.buttonGap}}>
              <View style={styles.inputCapsule}>
                <SearchNormal1 size={18} color={colors.textMuted} variant="Bold" />
                <TextInput
                  style={styles.input}
                  value={search}
                  onChangeText={setSearch}
                  placeholder="Rechercher un marchand ou une référence…"
                  placeholderTextColor={colors.textMuted}
                />
              </View>

              <ScrollView
                horizontal
                showsHorizontalScrollIndicator={false}
                contentContainerStyle={styles.filterRow}>
                {(['ALL', 'APPROVED', 'PENDING', 'REJECTED', 'EXPIRED'] as Filter[]).map(st => (
                  <Pressable
                    key={st}
                    style={[styles.filterChip, filter === st && styles.filterChipActive]}
                    onPress={() => setFilter(st)}>
                    <Text
                      style={[
                        styles.filterChipText,
                        filter === st && {color: colors.btnPrimaryFg},
                      ]}>
                      {st === 'ALL' ? 'Tout' : STATUS_LABEL[st]}
                    </Text>
                  </Pressable>
                ))}
              </ScrollView>
            </View>

            {filteredItems.length === 0 ? (
              <View style={styles.emptyWrap}>
                <View style={styles.badgeLg}>
                  <DocumentText size={32} color={colors.accentPrimary} variant="Bold" />
                </View>
                <Text style={styles.emptyTitle}>Aucune transaction affichée</Text>
                <Text style={styles.emptySub}>
                  Les paiements validés ou reçus pour {customerRef} apparaîtront ici.
                </Text>
                <Pressable style={styles.pillBtn} onPress={onRefresh}>
                  <Text style={styles.pillBtnText}>Actualiser</Text>
                </Pressable>
              </View>
            ) : (
              <View style={styles.groupedList}>
                {filteredItems.map((item, idx) => (
                  <React.Fragment key={item.id}>
                    {idx > 0 && <View style={styles.divider} />}
                    <Pressable
                      style={styles.activityRow}
                      onPress={() =>
                        item.status === 'PENDING'
                          ? handleOpenPendingPayment(item)
                          : setDetailItem(item)
                      }>
                      <View style={styles.badgeSm}>
                        {item.status === 'APPROVED' ? (
                          <TickCircle size={20} color={colors.accentPrimary} variant="Bold" />
                        ) : item.status === 'PENDING' ? (
                          <Timer1 size={20} color={colors.warning} variant="Bold" />
                        ) : (
                          <CloseCircle size={20} color={colors.danger} variant="Bold" />
                        )}
                      </View>
                      <View style={{flex: 1}}>
                        <Text style={styles.settingTitle}>{item.merchant_name}</Text>
                        <Text style={styles.accountSub} numberOfLines={1}>
                          {item.description}
                        </Text>
                        <Text style={styles.dateSub}>
                          {formatDate(item.resolved_at || item.created_at)}
                        </Text>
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
                                  ? colors.accentPrimary
                                  : item.status === 'PENDING'
                                    ? colors.warning
                                    : colors.danger,
                            },
                          ]}>
                          {STATUS_LABEL[item.status]}
                        </Text>
                      </View>
                    </Pressable>
                  </React.Fragment>
                ))}
              </View>
            )}
          </View>
        ) : (
          <View style={{gap: spacing.sectionGap}}>
            <Text style={styles.pageTitle}>Appareil & Connexion</Text>

            <View style={styles.groupedList}>
              <View style={styles.settingRow}>
                <View style={styles.badgeSm}>
                  <ShieldTick size={20} color={colors.accentPrimary} variant="Bold" />
                </View>
                <View style={{flex: 1}}>
                  <Text style={styles.settingTitle}>Clé matérielle ECDSA</Text>
                  <Text style={styles.accountSub}>
                    {hasHardwareKey
                      ? 'Paire de clés Android Keystore prête'
                      : 'Générée lors de l’activation'}
                  </Text>
                </View>
              </View>

              <View style={styles.divider} />

              <View style={styles.settingRow}>
                <View style={styles.badgeSm}>
                  <Notification size={20} color={colors.accentPrimary} variant="Bold" />
                </View>
                <View style={{flex: 1}}>
                  <Text style={styles.settingTitle}>Notifications heads-up</Text>
                  <Text style={styles.accountSub}>
                    {notificationsActive
                      ? 'Canal haute priorité actif'
                      : 'Permission requise pour les paiements'}
                  </Text>
                </View>
                <Pressable
                  style={styles.miniPillBtn}
                  onPress={() =>
                    notificationsActive
                      ? openSystemNotificationSettings()
                      : handleActivateNotifications(false)
                  }>
                  <Text style={styles.miniPillText}>
                    {notificationsActive ? 'Réglages' : 'Activer'}
                  </Text>
                </Pressable>
              </View>

              <View style={styles.divider} />

              <View style={styles.settingRow}>
                <View style={styles.badgeSm}>
                  <FingerScan size={20} color={colors.accentPrimary} variant="Bold" />
                </View>
                <View style={{flex: 1}}>
                  <Text style={styles.settingTitle}>Validation biométrique</Text>
                  <Text style={styles.accountSub}>Empreinte / Face ID par défaut</Text>
                </View>
                <Switch
                  value={biometricLock}
                  onValueChange={setBiometricLock}
                  trackColor={{false: colors.bgSurfaceElevated, true: colors.accentPrimary}}
                  thumbColor={biometricLock ? colors.btnPrimaryBg : colors.textSecondary}
                />
              </View>
            </View>

            <View style={{gap: spacing.buttonGap}}>
              <Text style={styles.sectionAccent}>Numéro vérifié</Text>
              <View style={styles.inputCapsule}>
                <Call size={18} color={colors.textMuted} variant="Bold" />
                <TextInput
                  style={styles.input}
                  value={customerRef}
                  onChangeText={setCustomerRef}
                  placeholder="+2290102030405"
                  placeholderTextColor={colors.textMuted}
                  keyboardType="phone-pad"
                />
              </View>

              <Text style={styles.sectionAccent}>Serveur backend</Text>
              <View style={styles.inputCapsule}>
                <CloudConnection size={18} color={colors.textMuted} variant="Bold" />
                <TextInput
                  style={styles.input}
                  value={apiUrl}
                  onChangeText={setApiUrl}
                  placeholder="http://10.0.2.2:8080"
                  placeholderTextColor={colors.textMuted}
                  autoCapitalize="none"
                  autoCorrect={false}
                />
              </View>
              {fcmToken ? (
                <Text style={styles.tokenHint} numberOfLines={1}>
                  Token push : {fcmToken}
                </Text>
              ) : null}
            </View>

            <Animated.View style={{transform: [{scale: btnScale}]}}>
              <Pressable
                style={[styles.pillBtn, {width: '100%'}, loading && {opacity: 0.7}]}
                onPressIn={onPressIn}
                onPressOut={onPressOut}
                onPress={() => handleActivateNotifications(false)}
                disabled={loading}>
                <Text style={styles.pillBtnText}>
                  {loading ? 'Synchronisation…' : 'Enregistrer et synchroniser'}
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

      {/* Détail d'une transaction de l'historique */}
      <Modal
        visible={Boolean(detailItem)}
        transparent
        animationType="fade"
        onRequestClose={() => setDetailItem(null)}>
        <View style={styles.detailBackdrop}>
          <View style={styles.detailCard}>
            <Text style={styles.detailTitle}>{detailItem?.merchant_name}</Text>
            <Text style={styles.detailAmount}>
              {detailItem?.amount_minor.toLocaleString('fr-FR')} {detailItem?.currency}
            </Text>
            <Text style={styles.accountSub}>{detailItem?.description}</Text>

            <View style={styles.divider} />
            <View style={styles.detailRow}>
              <Text style={styles.detailKey}>Statut</Text>
              <Text style={styles.detailVal}>
                {detailItem ? STATUS_LABEL[detailItem.status] : ''}
              </Text>
            </View>
            <View style={styles.detailRow}>
              <Text style={styles.detailKey}>Date</Text>
              <Text style={styles.detailVal}>
                {formatDate(detailItem?.resolved_at || detailItem?.created_at)}
              </Text>
            </View>
            <View style={styles.detailRow}>
              <Text style={styles.detailKey}>Référence</Text>
              <Text style={styles.detailVal}>{detailItem?.id}</Text>
            </View>

            <Pressable
              style={[styles.pillBtn, {width: '100%', marginTop: 8}]}
              onPress={() => setDetailItem(null)}>
              <Text style={styles.pillBtnText}>Fermer</Text>
            </Pressable>
          </View>
        </View>
      </Modal>

      {/* Barre de statut synchronisée */}
      <View style={styles.syncBar}>
        <CloudConnection
          size={16}
          color={backendOnline === false ? colors.danger : colors.accentPrimary}
          variant="Bold"
        />
        <Text style={styles.syncText}>{syncText}</Text>
      </View>

      {/* Bottom navigation */}
      <View style={styles.bottomNav}>
        <Pressable style={styles.navItem} onPress={() => setTab('activity')}>
          <View style={[styles.navPill, tab === 'activity' && styles.navPillActive]}>
            <DocumentText
              size={18}
              color={tab === 'activity' ? colors.textPrimary : colors.textMuted}
              variant="Bold"
            />
          </View>
          <Text style={[styles.navLabel, tab === 'activity' && {color: colors.textPrimary}]}>
            Historique
          </Text>
        </Pressable>

        <Pressable style={styles.navItem} onPress={() => setTab('device')}>
          <View style={[styles.navPill, tab === 'device' && styles.navPillActive]}>
            <AddSquare
              size={18}
              color={tab === 'device' ? colors.textPrimary : colors.textMuted}
              variant="Bold"
            />
          </View>
          <Text style={[styles.navLabel, tab === 'device' && {color: colors.textPrimary}]}>
            Appareil
          </Text>
        </Pressable>
      </View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  safe: {flex: 1, backgroundColor: colors.bgCanvas},
  centerScreen: {flex: 1, alignItems: 'center', justifyContent: 'center'},
  onboardingScroll: {
    flexGrow: 1,
    paddingHorizontal: spacing.containerNarrow,
    paddingVertical: 32,
    justifyContent: 'center',
    alignItems: 'center',
    gap: 16,
  },
  onboardingTitle: {
    ...typography.h1,
    color: colors.textPrimary,
    textAlign: 'center',
  },
  onboardingSub: {
    ...typography.body,
    color: colors.textSecondary,
    textAlign: 'center',
    marginBottom: 8,
  },
  cardBlock: {
    width: '100%',
    backgroundColor: colors.bgSurface,
    borderRadius: radius.card,
    borderWidth: 1,
    borderColor: colors.borderSubtle,
    padding: spacing.cardPadding,
    gap: spacing.buttonGap,
  },
  featureRow: {flexDirection: 'row', alignItems: 'center', gap: 12, paddingVertical: 4},
  featureText: {...typography.body, color: colors.textPrimary, flex: 1},
  divider: {height: 1, backgroundColor: colors.borderSubtle},
  inlineLink: {flexDirection: 'row', alignItems: 'center', gap: 6, paddingVertical: 4},
  inlineLinkText: {...typography.caption, color: colors.accentSecondary, fontWeight: '600'},
  secondaryBtn: {
    height: spacing.buttonHeight,
    backgroundColor: colors.btnSecondaryBg,
    borderRadius: radius.pill,
    paddingHorizontal: 20,
    alignItems: 'center',
    justifyContent: 'center',
  },
  secondaryBtnText: {...typography.item, color: colors.btnSecondaryFg},
  errorText: {...typography.caption, color: colors.danger, fontWeight: '600'},

  appBar: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: spacing.screenX,
    paddingTop: 10,
    paddingBottom: 12,
    backgroundColor: colors.bgCanvas,
    borderBottomWidth: 1,
    borderBottomColor: colors.borderSubtle,
  },
  appBarLogo: {
    width: 34,
    height: 34,
    borderRadius: 10,
    backgroundColor: colors.btnPrimaryBg,
    alignItems: 'center',
    justifyContent: 'center',
  },
  appBarTitle: {...typography.subtitle, color: colors.textPrimary},
  appBarSub: {...typography.caption, color: colors.textSecondary},
  notifBadge: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 5,
    paddingHorizontal: 10,
    paddingVertical: 5,
    borderRadius: radius.pill,
  },
  notifBadgeText: {...typography.caption, fontWeight: '600'},
  iconBtn: {
    width: 34,
    height: 34,
    borderRadius: radius.pill,
    backgroundColor: colors.bgSurface,
    alignItems: 'center',
    justifyContent: 'center',
    borderWidth: 1,
    borderColor: colors.borderSubtle,
  },

  scroll: {
    flexGrow: 1,
    paddingHorizontal: spacing.screenX,
    paddingTop: 16,
    paddingBottom: 28,
  },
  pageTitle: {...typography.h1, color: colors.textPrimary},

  badgeSm: {
    width: 42,
    height: 42,
    borderRadius: radius.pill,
    backgroundColor: colors.bgSurfaceElevated,
    alignItems: 'center',
    justifyContent: 'center',
  },
  badgeLg: {
    width: 72,
    height: 72,
    borderRadius: radius.pill,
    backgroundColor: colors.accentPrimarySoft,
    alignItems: 'center',
    justifyContent: 'center',
    marginBottom: 4,
  },

  warnBanner: {
    backgroundColor: colors.dangerSoft,
    borderWidth: 1,
    borderColor: colors.danger,
    borderRadius: radius.card,
    padding: spacing.cardPadding,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  warnTitle: {...typography.item, color: colors.danger, fontWeight: '600'},

  pendingBanner: {
    backgroundColor: colors.accentPrimaryTint,
    borderWidth: 1,
    borderColor: colors.accentPrimary,
    borderRadius: radius.card,
    padding: spacing.cardPadding,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  pendingTitle: {...typography.item, color: colors.accentPrimary, fontWeight: '600'},
  miniPillBtn: {
    backgroundColor: colors.btnPrimaryBg,
    paddingHorizontal: 14,
    paddingVertical: 8,
    borderRadius: radius.pill,
  },
  miniPillText: {...typography.caption, color: colors.btnPrimaryFg, fontWeight: '600'},

  summaryCard: {
    backgroundColor: colors.bgSurface,
    borderRadius: radius.card,
    borderWidth: 1,
    borderColor: colors.borderSubtle,
    padding: spacing.cardPadding,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  summaryLabel: {...typography.caption, color: colors.textSecondary},
  summaryValue: {
    ...typography.h1,
    fontSize: 22,
    lineHeight: 28,
    color: colors.textPrimary,
    marginTop: 2,
  },
  summaryCountPill: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    backgroundColor: colors.accentPrimarySoft,
    paddingHorizontal: 12,
    paddingVertical: 6,
    borderRadius: radius.pill,
  },
  summaryCountText: {...typography.caption, color: colors.accentPrimary, fontWeight: '600'},

  filterRow: {gap: 8, paddingVertical: 2},
  filterChip: {
    backgroundColor: colors.bgSurface,
    borderRadius: radius.pill,
    paddingHorizontal: 14,
    paddingVertical: 8,
    borderWidth: 1,
    borderColor: colors.borderSubtle,
  },
  filterChipActive: {backgroundColor: colors.btnPrimaryBg, borderColor: colors.btnPrimaryBg},
  filterChipText: {...typography.caption, color: colors.textSecondary, fontWeight: '500'},

  groupedList: {
    backgroundColor: colors.bgSurface,
    borderRadius: radius.card,
    borderWidth: 1,
    borderColor: colors.borderSubtle,
    overflow: 'hidden',
  },
  activityRow: {
    padding: spacing.cardPadding,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  amountText: {...typography.item, color: colors.textPrimary, fontWeight: '600'},
  statusTag: {...typography.caption, fontWeight: '600', marginTop: 2},
  dateSub: {...typography.caption, color: colors.textMuted, marginTop: 2},

  emptyWrap: {alignItems: 'center', paddingTop: 24, paddingHorizontal: spacing.screenX, gap: 10},
  emptyTitle: {...typography.subtitle, color: colors.textPrimary, textAlign: 'center'},
  emptySub: {...typography.body, color: colors.textSecondary, textAlign: 'center'},

  pillBtn: {
    height: spacing.buttonHeight,
    backgroundColor: colors.btnPrimaryBg,
    borderRadius: radius.pill,
    paddingHorizontal: 26,
    alignItems: 'center',
    justifyContent: 'center',
  },
  pillBtnText: {...typography.item, color: colors.btnPrimaryFg, fontWeight: '600'},

  accountSub: {...typography.body, fontSize: 13, lineHeight: 18, color: colors.textSecondary},
  settingRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    padding: spacing.cardPadding,
  },
  settingTitle: {...typography.item, color: colors.textPrimary},
  sectionAccent: {...typography.caption, color: colors.accentPrimary, fontWeight: '600'},
  inputCapsule: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    backgroundColor: colors.bgSurfaceElevated,
    borderRadius: radius.pill,
    paddingHorizontal: 16,
    height: 50,
    borderWidth: 1,
    borderColor: colors.borderSubtle,
  },
  input: {...typography.body, flex: 1, color: colors.textPrimary, paddingVertical: 8},
  tokenHint: {...typography.caption, color: colors.textMuted},

  detailBackdrop: {
    flex: 1,
    backgroundColor: 'rgba(0,0,0,0.72)',
    justifyContent: 'center',
    padding: spacing.containerNarrow,
  },
  detailCard: {
    backgroundColor: colors.bgSurface,
    borderRadius: radius.media,
    borderWidth: 1,
    borderColor: colors.borderSubtle,
    padding: 20,
    gap: 10,
  },
  detailTitle: {...typography.subtitle, color: colors.textPrimary},
  detailAmount: {...typography.h1, color: colors.accentPrimary},
  detailRow: {flexDirection: 'row', justifyContent: 'space-between', gap: 12},
  detailKey: {...typography.body, color: colors.textSecondary},
  detailVal: {
    ...typography.body,
    color: colors.textPrimary,
    fontWeight: '500',
    flexShrink: 1,
    textAlign: 'right',
  },

  syncBar: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 8,
    paddingVertical: 8,
    borderTopWidth: 1,
    borderTopColor: colors.borderSubtle,
    backgroundColor: colors.bgCanvas,
  },
  syncText: {...typography.caption, color: colors.textMuted},
  bottomNav: {
    flexDirection: 'row',
    backgroundColor: colors.bgSurface,
    paddingTop: 8,
    paddingBottom: 14,
    borderTopWidth: 1,
    borderTopColor: colors.borderSubtle,
  },
  navItem: {flex: 1, alignItems: 'center', gap: 4},
  navPill: {paddingHorizontal: 22, paddingVertical: 6, borderRadius: radius.pill},
  navPillActive: {backgroundColor: colors.bgSurfaceElevated},
  navLabel: {...typography.caption, color: colors.textMuted, fontWeight: '500'},
});
