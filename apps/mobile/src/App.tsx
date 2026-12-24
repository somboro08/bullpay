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
} from './nativeBridge';
import {colors, radius} from './theme';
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

  // Initial load from Android SharedPreferences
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
        <StatusBar barStyle="light-content" backgroundColor={colors.bg} translucent={false} />
        <View style={styles.centerScreen}>
          <ActivityIndicator size="large" color={colors.yellow} />
        </View>
      </SafeAreaView>
    );
  }

  if (step === 'auth') {
    return (
      <SafeAreaView style={styles.safe}>
        <StatusBar barStyle="light-content" backgroundColor={colors.bg} translucent={false} />
        <ScrollView contentContainerStyle={styles.onboardingScroll} keyboardShouldPersistTaps="handled">
          <View style={styles.badgeLg}>
            <Wallet3 size={34} color={colors.yellow} variant="Bold" />
          </View>
          <Text style={styles.onboardingTitle}>Bienvenue sur Bullpay</Text>
          <Text style={styles.onboardingSub}>
            Identifiez-vous avec votre numéro de téléphone pour recevoir et valider vos paiements
            instantanés par notification.
          </Text>

          <View style={styles.cardBlock}>
            <Text style={styles.sectionYellow}>Numéro de téléphone</Text>
            <View style={styles.inputCapsule}>
              <Call size={18} color={colors.yellow} variant="Bold" />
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
              <Setting2 size={16} color={colors.textMuted} variant="Bold" />
              <Text style={styles.inlineLinkText}>
                {showServerInput ? 'Masquer le serveur backend' : 'Configurer le serveur backend'}
              </Text>
            </Pressable>

            {showServerInput && (
              <View style={{gap: 8}}>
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
        <StatusBar barStyle="light-content" backgroundColor={colors.bg} translucent={false} />
        <ScrollView contentContainerStyle={styles.onboardingScroll}>
          <View style={styles.badgeLg}>
            <Notification size={34} color={colors.yellow} variant="Bold" />
          </View>
          <Text style={styles.onboardingTitle}>Activer les notifications</Text>
          <Text style={styles.onboardingSub}>
            Bullpay fonctionne grâce aux notifications haute priorité : lorsqu’un marchand demande un
            paiement, une bannière apparaît par-dessus vos applications et ouvre le modal sécurisé.
          </Text>

          <View style={styles.cardBlock}>
            <View style={styles.featureRow}>
              <ShieldTick size={20} color={colors.yellow} variant="Bold" />
              <Text style={styles.featureText}>
                100 % standard Android (aucune permission intrusive).
              </Text>
            </View>
            <View style={styles.featureRow}>
              <FingerScan size={20} color={colors.yellow} variant="Bold" />
              <Text style={styles.featureText}>
                Validation par empreinte / Face ID directement au tap.
              </Text>
            </View>
            <View style={styles.featureRow}>
              <Call size={20} color={colors.yellow} variant="Bold" />
              <Text style={styles.featureText}>Numéro associé : {customerRef}</Text>
            </View>
          </View>

          {authError && <Text style={styles.errorText}>{authError}</Text>}

          <Pressable
            style={[styles.pillBtn, {width: '100%'}, loading && {opacity: 0.7}]}
            onPress={() => handleActivateNotifications(true)}
            disabled={loading}>
            <Text style={styles.pillBtnText}>
              {loading ? 'Activation…' : 'Activer les notifications'}
            </Text>
          </Pressable>

          <Pressable style={styles.ghostBtn} onPress={() => setStep('app')}>
            <Text style={styles.ghostBtnText}>Accéder à l’historique sans activer</Text>
          </Pressable>
        </ScrollView>
      </SafeAreaView>
    );
  }

  return (
    <SafeAreaView style={styles.safe}>
      <StatusBar barStyle="light-content" backgroundColor={colors.bg} translucent={false} />

      {/* App Bar dédiée et protégée de la barre d'état */}
      <View style={styles.appBar}>
        <View style={{flexDirection: 'row', alignItems: 'center', gap: 10}}>
          <View style={styles.appBarLogo}>
            <Wallet3 size={18} color={colors.yellowInk} variant="Bold" />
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
              {backgroundColor: notificationsActive ? colors.yellowBadge : '#2B1D1D'},
            ]}>
            <Notification
              size={14}
              color={notificationsActive ? colors.yellow : colors.danger}
              variant="Bold"
            />
            <Text
              style={[
                styles.notifBadgeText,
                {color: notificationsActive ? colors.yellow : colors.danger},
              ]}>
              {notificationsActive ? 'Actif' : 'Inactif'}
            </Text>
          </View>
          <Pressable style={styles.iconBtn} onPress={handleLogout}>
            <LogoutCurve size={18} color={colors.textMuted} variant="Bold" />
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
            tintColor={colors.yellow}
          />
        }>
        {tab === 'activity' ? (
          <View style={{gap: 14}}>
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

            {/* Résumé de l'historique validé */}
            <View style={styles.summaryCard}>
              <View>
                <Text style={styles.summaryLabel}>Transactions validées</Text>
                <Text style={styles.summaryValue}>
                  {approvedStats.total.toLocaleString('fr-FR')} {approvedStats.currency}
                </Text>
              </View>
              <View style={styles.summaryCountPill}>
                <TickCircle size={16} color={colors.success} variant="Bold" />
                <Text style={styles.summaryCountText}>{approvedStats.count} validée(s)</Text>
              </View>
            </View>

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
                  <Text style={[styles.filterChipText, filter === st && {color: colors.yellowInk}]}>
                    {st === 'ALL' ? 'Tout' : STATUS_LABEL[st]}
                  </Text>
                </Pressable>
              ))}
            </ScrollView>

            {filteredItems.length === 0 ? (
              <View style={styles.emptyWrap}>
                <View style={styles.badgeLg}>
                  <DocumentText size={32} color={colors.yellow} variant="Bold" />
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
              <View style={{gap: 10}}>
                {filteredItems.map(item => (
                  <Pressable
                    key={item.id}
                    style={styles.activityCard}
                    onPress={() =>
                      item.status === 'PENDING'
                        ? handleOpenPendingPayment(item)
                        : setDetailItem(item)
                    }>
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
          <View style={{gap: 14}}>
            <Text style={styles.pageTitle}>Appareil & Connexion</Text>

            <View style={styles.accountCard}>
              <View style={styles.badgeSm}>
                <ShieldTick size={20} color={colors.yellow} variant="Bold" />
              </View>
              <View style={{flex: 1}}>
                <Text style={styles.accountTitle}>Clé matérielle ECDSA</Text>
                <Text style={styles.accountSub}>
                  {hasHardwareKey
                    ? 'Paire de clés Android Keystore prête'
                    : 'Générée lors de l’activation'}
                </Text>
              </View>
            </View>

            <View style={styles.settingRow}>
              <View style={styles.badgeSm}>
                <Notification size={20} color={colors.yellow} variant="Bold" />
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
                placeholder="+2290102030405"
                placeholderTextColor={colors.textMuted}
                keyboardType="phone-pad"
              />
            </View>

            <Text style={styles.sectionYellow}>Serveur backend</Text>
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

            <Animated.View style={{transform: [{scale: btnScale}], marginTop: 4}}>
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

            <View style={styles.detailDivider} />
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
              style={[styles.pillBtn, {width: '100%', marginTop: 14}]}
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
          color={backendOnline === false ? colors.danger : colors.success}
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
              color={tab === 'activity' ? colors.text : colors.textMuted}
              variant="Bold"
            />
          </View>
          <Text style={[styles.navLabel, tab === 'activity' && {color: colors.text}]}>
            Historique
          </Text>
        </Pressable>

        <Pressable style={styles.navItem} onPress={() => setTab('device')}>
          <View style={[styles.navPill, tab === 'device' && styles.navPillActive]}>
            <AddSquare
              size={18}
              color={tab === 'device' ? colors.text : colors.textMuted}
              variant="Bold"
            />
          </View>
          <Text style={[styles.navLabel, tab === 'device' && {color: colors.text}]}>
            Appareil
          </Text>
        </Pressable>
      </View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  safe: {flex: 1, backgroundColor: colors.bg},
  centerScreen: {flex: 1, alignItems: 'center', justifyContent: 'center'},
  onboardingScroll: {
    flexGrow: 1,
    paddingHorizontal: 22,
    paddingVertical: 32,
    justifyContent: 'center',
    alignItems: 'center',
    gap: 14,
  },
  onboardingTitle: {color: colors.text, fontSize: 24, fontWeight: '700', textAlign: 'center'},
  onboardingSub: {
    color: colors.textMuted,
    fontSize: 14,
    lineHeight: 20,
    textAlign: 'center',
    marginBottom: 8,
  },
  cardBlock: {
    width: '100%',
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
    padding: 16,
    gap: 12,
  },
  featureRow: {flexDirection: 'row', alignItems: 'center', gap: 10},
  featureText: {color: colors.text, fontSize: 13.5, flex: 1, lineHeight: 19},
  inlineLink: {flexDirection: 'row', alignItems: 'center', gap: 6, paddingVertical: 4},
  inlineLinkText: {color: colors.textMuted, fontSize: 13, fontWeight: '600'},
  secondaryBtn: {
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: radius.md,
    paddingVertical: 10,
    alignItems: 'center',
  },
  secondaryBtnText: {color: colors.text, fontSize: 13, fontWeight: '600'},
  ghostBtn: {paddingVertical: 10},
  ghostBtnText: {color: colors.textMuted, fontSize: 13.5, fontWeight: '600'},
  errorText: {color: colors.danger, fontSize: 13, fontWeight: '600'},

  appBar: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: 18,
    paddingTop: 10,
    paddingBottom: 12,
    backgroundColor: colors.bg,
    borderBottomWidth: 1,
    borderBottomColor: colors.border,
  },
  appBarLogo: {
    width: 34,
    height: 34,
    borderRadius: 10,
    backgroundColor: colors.yellow,
    alignItems: 'center',
    justifyContent: 'center',
  },
  appBarTitle: {color: colors.text, fontSize: 17, fontWeight: '700'},
  appBarSub: {color: colors.textMuted, fontSize: 12},
  notifBadge: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 5,
    paddingHorizontal: 10,
    paddingVertical: 5,
    borderRadius: radius.pill,
  },
  notifBadgeText: {fontSize: 12, fontWeight: '700'},
  iconBtn: {
    width: 34,
    height: 34,
    borderRadius: 17,
    backgroundColor: colors.surface,
    alignItems: 'center',
    justifyContent: 'center',
  },

  scroll: {flexGrow: 1, paddingHorizontal: 18, paddingTop: 14, paddingBottom: 24},
  pageTitle: {color: colors.text, fontSize: 22, fontWeight: '700'},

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

  warnBanner: {
    backgroundColor: '#231618',
    borderWidth: 1,
    borderColor: colors.danger,
    borderRadius: radius.lg,
    padding: 12,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
  },
  warnTitle: {color: colors.danger, fontSize: 14, fontWeight: '700'},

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
    paddingHorizontal: 14,
    paddingVertical: 7,
    borderRadius: radius.pill,
  },
  miniPillText: {color: colors.yellowInk, fontWeight: '700', fontSize: 13},

  summaryCard: {
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
    padding: 14,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  summaryLabel: {color: colors.textMuted, fontSize: 12.5, fontWeight: '600'},
  summaryValue: {color: colors.text, fontSize: 20, fontWeight: '700', marginTop: 2},
  summaryCountPill: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    backgroundColor: '#162820',
    paddingHorizontal: 10,
    paddingVertical: 6,
    borderRadius: radius.pill,
  },
  summaryCountText: {color: colors.success, fontSize: 12.5, fontWeight: '700'},

  filterRow: {gap: 8, paddingVertical: 2},
  filterChip: {
    backgroundColor: colors.surface,
    borderRadius: radius.pill,
    paddingHorizontal: 14,
    paddingVertical: 7,
    borderWidth: 1,
    borderColor: colors.border,
  },
  filterChipActive: {backgroundColor: colors.yellow, borderColor: colors.yellow},
  filterChipText: {color: colors.textMuted, fontSize: 12.5, fontWeight: '600'},

  activityCard: {
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    padding: 13,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    borderWidth: 1,
    borderColor: colors.border,
  },
  amountText: {color: colors.text, fontSize: 14.5, fontWeight: '700'},
  statusTag: {fontSize: 11.5, fontWeight: '700', marginTop: 2},
  dateSub: {color: colors.textMuted, fontSize: 11.5, marginTop: 2},

  emptyWrap: {alignItems: 'center', paddingTop: 28, paddingHorizontal: 16, gap: 10},
  emptyTitle: {color: colors.text, fontSize: 19, fontWeight: '700', textAlign: 'center'},
  emptySub: {color: colors.textMuted, fontSize: 13.5, lineHeight: 20, textAlign: 'center'},

  pillBtn: {
    marginTop: 8,
    backgroundColor: colors.yellow,
    borderRadius: radius.pill,
    paddingVertical: 14,
    paddingHorizontal: 26,
    alignItems: 'center',
  },
  pillBtnText: {color: colors.yellowInk, fontSize: 15.5, fontWeight: '700'},

  accountCard: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    padding: 14,
    borderWidth: 1,
    borderColor: colors.border,
  },
  accountTitle: {color: colors.text, fontSize: 16, fontWeight: '700'},
  accountSub: {color: colors.textMuted, fontSize: 13, marginTop: 2},
  settingRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    padding: 14,
    borderWidth: 1,
    borderColor: colors.border,
  },
  settingTitle: {color: colors.text, fontSize: 15.5, fontWeight: '600'},
  sectionYellow: {color: colors.yellowText, fontSize: 13.5, fontWeight: '700', marginTop: 4},
  inputCapsule: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    backgroundColor: colors.surfaceStrong,
    borderRadius: radius.pill,
    paddingHorizontal: 16,
    paddingVertical: 6,
    borderWidth: 1,
    borderColor: colors.border,
  },
  input: {flex: 1, color: colors.text, fontSize: 15, paddingVertical: 8},
  tokenHint: {color: colors.textMuted, fontSize: 11.5},

  detailBackdrop: {
    flex: 1,
    backgroundColor: 'rgba(0,0,0,0.65)',
    justifyContent: 'center',
    padding: 20,
  },
  detailCard: {
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
    padding: 20,
    gap: 8,
  },
  detailTitle: {color: colors.text, fontSize: 18, fontWeight: '700'},
  detailAmount: {color: colors.yellow, fontSize: 22, fontWeight: '700'},
  detailDivider: {height: 1, backgroundColor: colors.border, marginVertical: 6},
  detailRow: {flexDirection: 'row', justifyContent: 'space-between', gap: 12},
  detailKey: {color: colors.textMuted, fontSize: 13},
  detailVal: {color: colors.text, fontSize: 13, fontWeight: '600', flexShrink: 1, textAlign: 'right'},

  syncBar: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 8,
    paddingVertical: 8,
    borderTopWidth: 1,
    borderTopColor: colors.border,
    backgroundColor: colors.bg,
  },
  syncText: {color: colors.textMuted, fontSize: 12.5, fontWeight: '500'},
  bottomNav: {
    flexDirection: 'row',
    backgroundColor: colors.surface,
    paddingTop: 8,
    paddingBottom: 14,
    borderTopWidth: 1,
    borderTopColor: colors.border,
  },
  navItem: {flex: 1, alignItems: 'center', gap: 4},
  navPill: {paddingHorizontal: 22, paddingVertical: 6, borderRadius: radius.pill},
  navPillActive: {backgroundColor: colors.yellowBadge},
  navLabel: {color: colors.textMuted, fontSize: 12, fontWeight: '600'},
});
