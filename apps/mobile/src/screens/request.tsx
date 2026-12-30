import React, {useCallback, useEffect, useState} from 'react';
import {View} from 'react-native';
import {FingerScan, Lock1} from 'iconsax-react-native';
import {api, ApiError, Payment} from '../core/api';
import {money, statusInfo} from '../core/format';
import {native} from '../core/native';
import {useSession} from '../core/session';
import {Appear, Button, ErrorText, Field, Sheet, Skeleton, State, Txt} from '../ui/kit';
import {PinPad} from '../ui/PinPad';
import {space, usePalette} from '../ui/theme';

const outcome: Partial<Record<Payment['status'], string>> = {
  PROCESSING: 'Le paiement est envoyé. Confirmez sur votre téléphone si votre opérateur le demande.',
  UNKNOWN: "Nous n'avons pas encore la réponse de l'opérateur. Ne payez pas une seconde fois.",
  APPROVED: 'Le paiement est confirmé.',
  REJECTED: 'Vous avez refusé cette demande.',
  CANCELLED: 'Le marchand a annulé cette demande.',
  EXPIRED: "Cette demande n'est plus valable.",
  FAILED: "Le paiement n'a pas abouti. Aucun montant n'est confirmé.",
};

/** bullpay://pay/{id} ou https://…/p/{id} */
export const paymentIdFrom = (url: string | null) => url?.match(/(?:\/\/pay\/|\/p\/)(pay_[A-Za-z0-9_-]+)/)?.[1];

/** Demande reçue. Elle est toujours relue sur le serveur ; la fermer ne l'annule pas. */
export function RequestSheet({id, onClose}: {id: string; onClose: () => void}) {
  const c = usePalette();
  const {biometricEnabled, user} = useSession();
  const [payment, setPayment] = useState<Payment>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [usePin, setUsePin] = useState(false);
  const [digits, setDigits] = useState('');

  const load = useCallback(async () => {
    try {
      setPayment(await api<Payment>(`/v1/me/payments/${encodeURIComponent(id)}`));
    } catch (e) {
      setError((e as ApiError).status === 404
        ? `Cette demande n'est pas adressée au numéro de ce compte (${user?.phone ?? 'inconnu'}). Vérifiez le numéro saisi à la commande.`
        : (e as Error).message);
    }
  }, [id, user?.phone]);

  useEffect(() => {
    load();
  }, [load]);
  const waiting = payment?.status === 'PROCESSING' || payment?.status === 'UNKNOWN';
  useEffect(() => {
    if (!waiting) {
      return;
    }
    const timer = setInterval(load, 3000);
    return () => clearInterval(timer);
  }, [waiting, load]);

  const act = async (job: () => Promise<Payment>) => {
    setBusy(true);
    setError('');
    try {
      setPayment(await job());
    } catch (e) {
      setError((e as Error).message);
      await load(); // le serveur dit ce qui s'est réellement passé
    } finally {
      setBusy(false);
    }
  };
  const confirm = (proof: {pin?: string; signature?: string}) =>
    act(() => api<Payment>(`/v1/me/payments/${id}/confirm`, 'POST', {digits, ...proof}));
  const biometric = async () => {
    try {
      const signature = await native.sign(`${id}|${digits}|biometric`, 'Valider le paiement');
      if (signature) {
        await confirm({signature});
      }
    } catch (e) {
      setError((e as Error).message);
    }
  };
  const reject = () => act(() => api<Payment>(`/v1/me/payments/${id}/reject`, 'POST', {reason: 'refused_by_user'}));

  if (!payment || payment.id !== id) {
    return (
      <Sheet onClose={onClose}>
        {error ? <><ErrorText message={error} /><Button label="Réessayer" onPress={() => { setError(''); load(); }} /></> : <Skeleton rows={3} />}
      </Sheet>
    );
  }
  const info = statusInfo[payment.status];
  const needDigits = payment.require_digits_match && digits.length !== 2;
  return (
    <Sheet onClose={onClose}>
      <Appear style={{alignItems: 'center', gap: space.xs}}>
        <Txt kind="heading" center>{payment.merchant_name}</Txt>
        <Txt kind="display" center>{money(payment.amount_minor, payment.currency)}</Txt>
        <Txt color={c.soft} center>{payment.description}</Txt>
      </Appear>
      {payment.status !== 'PENDING' ? (
        <>
          <State icon={info.icon} tone={info.tone === 'danger' ? 'danger' : undefined} title={info.label} text={outcome[payment.status]} />
          <Button label="Fermer" onPress={onClose} />
        </>
      ) : (
        <>
          {payment.require_digits_match ? (
            <Field label="Les 2 chiffres affichés par le marchand" value={digits} keyboardType="number-pad"
              onChangeText={t => setDigits(t.replace(/\D/g, '').slice(0, 2))} style={{fontSize: 30, textAlign: 'center'}} />
          ) : null}
          <ErrorText message={error} />
          {usePin || !biometricEnabled ? (
            <View style={{gap: space.sm}}>
              <Txt kind="label" center>{needDigits ? "Saisissez d'abord les 2 chiffres" : 'Votre PIN pour payer'}</Txt>
              <PinPad busy={busy || needDigits} onComplete={pin => confirm({pin})}
                onBiometric={biometricEnabled && !needDigits ? biometric : undefined} />
            </View>
          ) : (
            <>
              <Button label="Payer avec l'empreinte" icon={FingerScan} busy={busy} disabled={needDigits} onPress={biometric} />
              <Button label="Utiliser mon PIN" icon={Lock1} tone="soft" disabled={busy} onPress={() => setUsePin(true)} />
            </>
          )}
          <Button label="Refuser" tone="danger" disabled={busy} onPress={reject} />
        </>
      )}
    </Sheet>
  );
}
