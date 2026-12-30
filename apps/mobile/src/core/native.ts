import {Linking, NativeModules, PermissionsAndroid, Platform} from 'react-native';

interface Bridge {
  secureGet(key: string): Promise<string>;
  secureSet(key: string, value: string): Promise<boolean>;
  secureRemove(key: string): Promise<boolean>;
  canUseBiometrics(): Promise<boolean>;
  getPublicKeyPem(): Promise<string>;
  signWithBiometrics(message: string, title: string): Promise<string>;
  getFcmToken(): Promise<string>;
  copyText(text: string): Promise<boolean>;
  areNotificationsEnabled(): Promise<boolean>;
  openNotificationSettings(): Promise<boolean>;
  pickImage(): Promise<string>;
  closeSheet(): Promise<boolean>;
  openApp(): Promise<boolean>;
  showDemoPayment(delaySeconds: number): Promise<boolean>;
  getConstants(): {demo: boolean};
}

const bridge = NativeModules.BullpayBridge as Bridge | undefined;

/** Sans module natif (iOS non implémenté), rien n'est conservé sur disque. */
const memory = new Map<string, string>();

export const native = {
  secureGet: async (k: string) => (bridge ? bridge.secureGet(k) : memory.get(k) ?? ''),
  secureSet: async (k: string, v: string) => void (bridge ? await bridge.secureSet(k, v) : memory.set(k, v)),
  secureRemove: async (k: string) => void (bridge ? await bridge.secureRemove(k) : memory.delete(k)),
  canUseBiometrics: async () => (bridge ? bridge.canUseBiometrics() : false),
  publicKey: async () => (bridge ? bridge.getPublicKeyPem() : ''),
  /** Signature en base64, ou chaîne vide si l'utilisateur annule. */
  sign: async (message: string, title: string) => (bridge ? bridge.signWithBiometrics(message, title) : ''),
  pushToken: async () => (bridge ? bridge.getFcmToken() : ''),
  copy: async (text: string) => void (await bridge?.copyText(text)),
  notificationsEnabled: async () => (bridge ? bridge.areNotificationsEnabled() : false),
  openNotificationSettings: async () => (bridge ? void (await bridge.openNotificationSettings()) : Linking.openSettings()),
  /** Photo choisie, réduite et encodée en JPEG base64 ; vide si annulé. */
  pickImage: async () => (bridge ? bridge.pickImage() : ''),
  /** Vrai seulement dans les builds de test. */
  demo: !!bridge?.getConstants?.().demo,
  /** Ferme la feuille flottante et revient à l'application précédente. */
  closeSheet: () => void bridge?.closeSheet(),
  openApp: () => void bridge?.openApp(),
  showDemoPayment: async (seconds: number) => void (await bridge?.showDemoPayment(seconds)),
  async askNotifications() {
    if (Platform.OS === 'android' && Number(Platform.Version) >= 33) {
      await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.POST_NOTIFICATIONS);
    }
  },
};
