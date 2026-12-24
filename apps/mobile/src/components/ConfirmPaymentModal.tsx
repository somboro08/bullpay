import React, {useEffect, useRef, useState} from 'react';
import {
  Animated,
  Modal,
  Pressable,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import {
  Clock,
  FingerScan,
  Lock1,
  ShieldTick,
  TickCircle,
  CloseCircle,
} from 'iconsax-react-native';
import {confirmPayment, rejectPayment} from '../api';
import {colors, radius, spacing, typography} from '../theme';
import {ActivityItem, AuthMethod} from '../types';

interface Props {
  payment: ActivityItem | null;
  biometricEnabled: boolean;
  onClose: () => void;
  onResolved: () => void;
}

function formatCountdown(expiresAt: string, nowMs: number): string {
  const diff = Math.max(0, Math.floor((new Date(expiresAt).getTime() - nowMs) / 1000));
  const m = Math.floor(diff / 60);
  const s = diff % 60;
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

export function ConfirmPaymentModal({payment, biometricEnabled, onClose, onResolved}: Props) {
  const [digit1, setDigit1] = useState('');
  const [digit2, setDigit2] = useState('');
  const [authMethod, setAuthMethod] = useState<AuthMethod>(biometricEnabled ? 'biometric' : 'pin');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<'approved' | 'rejected' | null>(null);
  const [nowMs, setNowMs] = useState(Date.now());

  const input2Ref = useRef<TextInput>(null);
  const shakeAnim = useRef(new Animated.Value(0)).current;

  useEffect(() => {
    if (!payment) return;
    setDigit1('');
    setDigit2('');
    setAuthMethod(biometricEnabled ? 'biometric' : 'pin');
    setError(null);
    setResult(null);
    setSubmitting(false);
    setNowMs(Date.now());

    const timer = setInterval(() => setNowMs(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [payment, biometricEnabled]);

  function triggerShake() {
    Animated.sequence([
      Animated.timing(shakeAnim, {toValue: -10, duration: 55, useNativeDriver: true}),
      Animated.timing(shakeAnim, {toValue: 10, duration: 55, useNativeDriver: true}),
      Animated.timing(shakeAnim, {toValue: -6, duration: 45, useNativeDriver: true}),
      Animated.timing(shakeAnim, {toValue: 0, duration: 45, useNativeDriver: true}),
    ]).start();
  }

  async function handleApprove() {
    if (!payment) return;
    const digits = `${digit1}${digit2}`.trim();
    if (payment.require_digits_match && digits.length !== 2) {
      setError('Saisissez les 2 chiffres affichés chez le marchand.');
      triggerShake();
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      await confirmPayment(payment.id, digits, authMethod);
      setResult('approved');
      onResolved();
      setTimeout(onClose, 950);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Erreur réseau');
      triggerShake();
    } finally {
      setSubmitting(false);
    }
  }

  async function handleReject() {
    if (!payment) return;
    setSubmitting(true);
    setError(null);
    try {
      await rejectPayment(payment.id, 'user_cancelled');
      setResult('rejected');
      onResolved();
      setTimeout(onClose, 800);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Refus impossible');
    } finally {
      setSubmitting(false);
    }
  }

  if (!payment) return null;

  return (
    <Modal visible={Boolean(payment)} transparent animationType="fade" onRequestClose={onClose}>
      <View style={styles.backdrop}>
        <View style={styles.sheet}>
          {result ? (
            <View style={styles.resultBox}>
              {result === 'approved' ? (
                <TickCircle size={52} color={colors.accentPrimary} variant="Bold" />
              ) : (
                <CloseCircle size={52} color={colors.danger} variant="Bold" />
              )}
              <Text
                style={[
                  styles.resultTitle,
                  {color: result === 'approved' ? colors.accentPrimary : colors.danger},
                ]}>
                {result === 'approved' ? 'Paiement confirmé' : 'Paiement refusé'}
              </Text>
              <Text style={styles.resultSub}>
                {result === 'approved'
                  ? `Validé par ${authMethod === 'biometric' ? 'biométrie' : 'PIN'}.`
                  : 'Aucun montant n’a été débité.'}
              </Text>
            </View>
          ) : (
            <>
              <View style={styles.head}>
                <View style={styles.badge}>
                  <ShieldTick size={22} color={colors.accentPrimary} variant="Bold" />
                </View>
                <View style={{flex: 1}}>
                  <Text style={styles.merchant}>{payment.merchant_name}</Text>
                  <Text style={styles.desc}>{payment.description}</Text>
                </View>
                <View style={styles.timerPill}>
                  <Clock size={12} color={colors.accentPrimary} variant="Bold" />
                  <Text style={styles.timerText}>{formatCountdown(payment.expires_at, nowMs)}</Text>
                </View>
              </View>

              <Text style={styles.amount}>
                {payment.amount_minor.toLocaleString('fr-FR')}{' '}
                <Text style={styles.currency}>{payment.currency}</Text>
              </Text>

              {payment.require_digits_match && (
                <Animated.View style={[styles.digitsBlock, {transform: [{translateX: shakeAnim}]}]}>
                  <Text style={styles.sectionLabel}>Confirmer les 2 chiffres</Text>
                  <View style={styles.digitsRow}>
                    <TextInput
                      style={styles.digitBox}
                      value={digit1}
                      onChangeText={t => {
                        const clean = t.replace(/\D/g, '').slice(0, 1);
                        setDigit1(clean);
                        setError(null);
                        if (clean.length === 1) input2Ref.current?.focus();
                      }}
                      keyboardType="number-pad"
                      maxLength={1}
                      placeholder="•"
                      placeholderTextColor={colors.textMuted}
                    />
                    <TextInput
                      ref={input2Ref}
                      style={styles.digitBox}
                      value={digit2}
                      onChangeText={t => {
                        const clean = t.replace(/\D/g, '').slice(0, 1);
                        setDigit2(clean);
                        setError(null);
                      }}
                      keyboardType="number-pad"
                      maxLength={1}
                      placeholder="•"
                      placeholderTextColor={colors.textMuted}
                    />
                  </View>
                </Animated.View>
              )}

              <View style={styles.methodRow}>
                <Pressable
                  style={[styles.methodChip, authMethod === 'biometric' && styles.methodChipActive]}
                  onPress={() => setAuthMethod('biometric')}>
                  <FingerScan
                    size={16}
                    color={authMethod === 'biometric' ? colors.accentPrimary : colors.textMuted}
                    variant="Bold"
                  />
                  <Text
                    style={[
                      styles.methodText,
                      authMethod === 'biometric' && {color: colors.accentPrimary},
                    ]}>
                    Biométrie
                  </Text>
                </Pressable>
                <Pressable
                  style={[styles.methodChip, authMethod === 'pin' && styles.methodChipActive]}
                  onPress={() => setAuthMethod('pin')}>
                  <Lock1
                    size={16}
                    color={authMethod === 'pin' ? colors.accentPrimary : colors.textMuted}
                    variant="Bold"
                  />
                  <Text
                    style={[
                      styles.methodText,
                      authMethod === 'pin' && {color: colors.accentPrimary},
                    ]}>
                    Code PIN
                  </Text>
                </Pressable>
              </View>

              {error && <Text style={styles.errorText}>{error}</Text>}

              <View style={styles.actions}>
                <Pressable
                  style={[styles.btnGhost, submitting && {opacity: 0.6}]}
                  onPress={handleReject}
                  disabled={submitting}>
                  <Text style={styles.btnGhostText}>Refuser</Text>
                </Pressable>
                <Pressable
                  style={[styles.btnPrimary, submitting && {opacity: 0.6}]}
                  onPress={handleApprove}
                  disabled={submitting}>
                  <Text style={styles.btnPrimaryText}>
                    {submitting ? 'Validation…' : 'Approuver'}
                  </Text>
                </Pressable>
              </View>
            </>
          )}
        </View>
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  backdrop: {
    flex: 1,
    backgroundColor: 'rgba(0,0,0,0.72)',
    justifyContent: 'flex-end',
    padding: spacing.screenX,
  },
  sheet: {
    backgroundColor: colors.bgSurface,
    borderRadius: radius.media,
    borderWidth: 1,
    borderColor: colors.borderSubtle,
    padding: 20,
    gap: 16,
  },
  head: {flexDirection: 'row', alignItems: 'center', gap: 12},
  badge: {
    width: 44,
    height: 44,
    borderRadius: radius.pill,
    backgroundColor: colors.accentPrimarySoft,
    alignItems: 'center',
    justifyContent: 'center',
  },
  merchant: {...typography.item, color: colors.textPrimary, fontWeight: '600'},
  desc: {...typography.caption, color: colors.textSecondary, marginTop: 2},
  timerPill: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 4,
    backgroundColor: colors.bgSurfaceElevated,
    paddingHorizontal: 10,
    paddingVertical: 5,
    borderRadius: radius.pill,
  },
  timerText: {
    ...typography.caption,
    color: colors.accentPrimary,
    fontWeight: '600',
    fontVariant: ['tabular-nums'],
  },
  amount: {
    ...typography.h1,
    fontSize: 32,
    lineHeight: 38,
    color: colors.textPrimary,
    fontVariant: ['tabular-nums'],
  },
  currency: {...typography.subtitle, color: colors.textSecondary},
  digitsBlock: {alignItems: 'center', gap: 10, paddingVertical: 6},
  sectionLabel: {...typography.caption, color: colors.accentPrimary, fontWeight: '600'},
  digitsRow: {flexDirection: 'row', gap: 14},
  digitBox: {
    width: 62,
    height: 62,
    borderRadius: radius.card,
    backgroundColor: colors.bgSurfaceElevated,
    borderWidth: 1,
    borderColor: colors.borderStrong,
    color: colors.textPrimary,
    fontSize: 26,
    fontWeight: '700',
    textAlign: 'center',
    fontVariant: ['tabular-nums'],
  },
  methodRow: {flexDirection: 'row', gap: spacing.buttonGap},
  methodChip: {
    flex: 1,
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    gap: 6,
    height: 42,
    borderRadius: radius.pill,
    backgroundColor: colors.bgSurfaceElevated,
  },
  methodChipActive: {
    backgroundColor: colors.accentPrimarySoft,
    borderWidth: 1,
    borderColor: colors.accentPrimary,
  },
  methodText: {...typography.caption, color: colors.textSecondary, fontWeight: '600'},
  errorText: {...typography.caption, color: colors.danger, textAlign: 'center', fontWeight: '600'},
  actions: {flexDirection: 'row', gap: spacing.buttonGap, marginTop: 4},
  btnGhost: {
    flex: 1,
    height: spacing.buttonHeight,
    borderRadius: radius.pill,
    backgroundColor: colors.btnSecondaryBg,
    alignItems: 'center',
    justifyContent: 'center',
  },
  btnGhostText: {...typography.item, color: colors.btnSecondaryFg},
  btnPrimary: {
    flex: 1.3,
    height: spacing.buttonHeight,
    borderRadius: radius.pill,
    backgroundColor: colors.btnPrimaryBg,
    alignItems: 'center',
    justifyContent: 'center',
  },
  btnPrimaryText: {...typography.item, color: colors.btnPrimaryFg, fontWeight: '600'},
  resultBox: {alignItems: 'center', paddingVertical: 28, gap: 10},
  resultTitle: {...typography.subtitle, fontSize: 20},
  resultSub: {...typography.body, color: colors.textSecondary},
});
