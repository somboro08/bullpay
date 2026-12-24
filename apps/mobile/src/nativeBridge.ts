import {NativeModules, PermissionsAndroid, Platform} from 'react-native';

export interface StoredDeviceConfig {
  customerRef: string;
  apiBaseUrl: string;
  fcmToken: string;
  notificationsEnabled: boolean;
}

interface BullpayBridgeNative {
  getStoredConfig(): Promise<StoredDeviceConfig>;
  saveConfig(customerRef: string, apiBaseUrl: string): Promise<boolean>;
  clearConfig(): Promise<boolean>;
  ensureNotificationChannel(): Promise<boolean>;
  openNotificationSettings(): Promise<boolean>;
  getPublicKeyPem(): Promise<string>;
  getFcmToken(): Promise<string>;
  openPaymentModal(
    paymentId: string,
    merchantName: string,
    description: String,
    amountMinor: number,
    currency: string,
    requireDigits: boolean,
  ): Promise<boolean>;
  triggerTestPaymentNotification(): Promise<boolean>;
}

const NativeBridge = NativeModules.BullpayBridge as BullpayBridgeNative | undefined;

export const DEFAULT_API_BASE_URL = 'http://10.0.2.2:8080';

export async function getStoredConfig(): Promise<StoredDeviceConfig> {
  if (Platform.OS === 'android' && NativeBridge) {
    return NativeBridge.getStoredConfig();
  }
  return {
    customerRef: '',
    apiBaseUrl: DEFAULT_API_BASE_URL,
    fcmToken: '',
    notificationsEnabled: false,
  };
}

export async function saveDeviceConfig(customerRef: string, apiBaseUrl: string): Promise<void> {
  if (Platform.OS === 'android' && NativeBridge) {
    await NativeBridge.saveConfig(customerRef, apiBaseUrl);
  }
}

export async function clearDeviceConfig(): Promise<void> {
  if (Platform.OS === 'android' && NativeBridge) {
    await NativeBridge.clearConfig();
  }
}

export async function requestAndSetupNotifications(): Promise<{
  granted: boolean;
  fcmToken: string;
  publicKeyPem: string;
}> {
  let granted = true;

  if (Platform.OS === 'android') {
    if (Platform.Version >= 33) {
      const res = await PermissionsAndroid.request(
        PermissionsAndroid.PERMISSIONS.POST_NOTIFICATIONS,
        {
          title: 'Activer les notifications Bullpay',
          message:
            'Indispensable pour recevoir la bannière de validation de paiement par-dessus vos applications.',
          buttonPositive: 'Autoriser',
          buttonNegative: 'Plus tard',
        },
      );
      granted = res === PermissionsAndroid.RESULTS.GRANTED;
    }

    if (NativeBridge) {
      const channelEnabled = await NativeBridge.ensureNotificationChannel();
      granted = granted && channelEnabled;
      const [fcmToken, publicKeyPem] = await Promise.all([
        NativeBridge.getFcmToken(),
        NativeBridge.getPublicKeyPem(),
      ]);
      return {granted, fcmToken, publicKeyPem};
    }
  }

  return {granted, fcmToken: '', publicKeyPem: ''};
}

export async function openSystemNotificationSettings(): Promise<void> {
  if (Platform.OS === 'android' && NativeBridge) {
    await NativeBridge.openNotificationSettings();
  }
}

export async function launchNativePaymentModal(
  paymentId: string,
  merchantName: string,
  description: string,
  amountMinor: number,
  currency: string,
  requireDigits: boolean,
): Promise<boolean> {
  if (Platform.OS === 'android' && NativeBridge) {
    return NativeBridge.openPaymentModal(
      paymentId,
      merchantName,
      description,
      amountMinor,
      currency,
      requireDigits,
    );
  }
  return false;
}

export async function triggerTestPaymentNotification(): Promise<boolean> {
  if (Platform.OS === 'android' && NativeBridge) {
    return NativeBridge.triggerTestPaymentNotification();
  }
  return false;
}
