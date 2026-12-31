// Notifications on this device (Web Push). The browser asks for permission
// only after a tap; the server sends through the browser's push service.
import { get, post } from './api.js?v=0.10.0';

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
  return (await status())?.this || false;
}

/** The server's view of this device: { this, urgency ("" = the default), default_urgency }, or null. */
export async function status() {
  if (!supported() || Notification.permission !== 'granted') return null;
  const { sub } = await subscription();
  if (!sub) return null;
  return post('/me/push/status', { endpoint: sub.endpoint });
}

/** How urgent notifications to this device are: "high", "normal" or "" (the default). */
export async function setUrgency(urgency) {
  const { sub } = await subscription();
  if (!sub) throw new Error('no subscription');
  await post('/me/push/urgency', { endpoint: sub.endpoint, urgency });
}

// the person this device has notifications for (to renew them by itself, see heal)
const FLAG = 'tt-push-for';

async function register(reg, old) {
  let sub = old;
  if (!sub) {
    const { key: k } = await get('/push/key');
    sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key(k) });
  }
  await post('/me/push', sub.toJSON());
}

/** Asks for permission (needs a tap) and registers this device for email. */
export async function enable(email) {
  if (await Notification.requestPermission() !== 'granted') throw new Error('denied');
  const { reg, sub } = await subscription();
  await register(reg, sub);
  if (email) localStorage.setItem(FLAG, email);
}

/** Renews the notifications of this device by itself: some systems (iPhone) drop the
 *  subscription, e.g. after an update of the app; then the server no longer reaches it.
 *  Only for the person who switched it on here and only with permission (no question). */
let healedAt = 0;
export async function heal(email) {
  if (!supported() || Notification.permission !== 'granted' || Date.now() - healedAt < 10 * 60 * 1000) return;
  const flag = localStorage.getItem(FLAG);
  if (flag && flag !== email) return; // switched on here by someone else
  healedAt = Date.now();
  const { reg, sub } = await subscription();
  if (!flag) { // switched on before this renewal existed: remember it if the server knows this device for email
    if (!sub || !(await post('/me/push/status', { endpoint: sub.endpoint })).this) return;
    localStorage.setItem(FLAG, email);
    return;
  }
  await register(reg, sub);
}

/** Switches this device off. */
export async function disable() {
  localStorage.removeItem(FLAG);
  const { sub } = await subscription();
  if (!sub) return;
  await post('/me/push/remove', { endpoint: sub.endpoint });
  await sub.unsubscribe();
}
