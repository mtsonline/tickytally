// Notifications on this device (Web Push). The browser asks for permission
// only after a tap; the server sends through the browser's push service.
import { get, post } from './api.js?v=23';

const key = (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(s.length / 4) * 4, '=')), c => c.charCodeAt(0));

export const supported = () => 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window;

// iPhone and iPad: notifications only for the app on the home screen
export const needsInstall = () => !supported() && /iPhone|iPad|iPod/.test(navigator.userAgent) ||
  (!supported() && navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);

export const blocked = () => supported() && Notification.permission === 'denied';

async function subscription() {
  // the service worker may be missing (e.g. blocked); do not wait forever
  const reg = await Promise.race([navigator.serviceWorker.ready, new Promise((_, no) => setTimeout(() => no(new Error('no service worker')), 5000))]);
  return { reg, sub: await reg.pushManager.getSubscription() };
}

/** Is this device switched on for the logged-in person? */
export async function active() {
  if (!supported() || Notification.permission !== 'granted') return false;
  const { sub } = await subscription();
  if (!sub) return false;
  const st = await post('/me/push/status', { endpoint: sub.endpoint });
  return st.this;
}

/** Asks for permission (needs a tap) and registers this device. */
export async function enable() {
  if (await Notification.requestPermission() !== 'granted') throw new Error('denied');
  const { reg, sub: old } = await subscription();
  const { key: k } = await get('/push/key');
  let sub = old;
  if (!sub) sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key(k) });
  await post('/me/push', sub.toJSON());
}

/** Switches this device off. */
export async function disable() {
  const { sub } = await subscription();
  if (!sub) return;
  await post('/me/push/remove', { endpoint: sub.endpoint });
  await sub.unsubscribe();
}
