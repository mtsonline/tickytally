// Passkeys (WebAuthn): JSON options from the server ↔ browser API.
import { post } from './api.js?v=0.11.7';

const b64 = {
  dec: (s) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(s.length / 4) * 4, '=')), c => c.charCodeAt(0)).buffer,
  enc: (buf) => btoa(String.fromCharCode(...new Uint8Array(buf))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''),
};

export const supported = () => !!(window.PublicKeyCredential && navigator.credentials);

function creationOptions(o) {
  const p = o.publicKey;
  if (PublicKeyCredential.parseCreationOptionsFromJSON) return PublicKeyCredential.parseCreationOptionsFromJSON(p);
  return { ...p, challenge: b64.dec(p.challenge), user: { ...p.user, id: b64.dec(p.user.id) },
    excludeCredentials: (p.excludeCredentials || []).map(c => ({ ...c, id: b64.dec(c.id) })) };
}

function requestOptions(o) {
  const p = o.publicKey;
  if (PublicKeyCredential.parseRequestOptionsFromJSON) return PublicKeyCredential.parseRequestOptionsFromJSON(p);
  return { ...p, challenge: b64.dec(p.challenge), allowCredentials: (p.allowCredentials || []).map(c => ({ ...c, id: b64.dec(c.id) })) };
}

function toJSON(cred) {
  if (cred.toJSON) return cred.toJSON();
  const r = cred.response;
  const out = { id: cred.id, rawId: b64.enc(cred.rawId), type: cred.type, clientExtensionResults: cred.getClientExtensionResults(), response: { clientDataJSON: b64.enc(r.clientDataJSON) } };
  if (r.attestationObject) Object.assign(out.response, { attestationObject: b64.enc(r.attestationObject), transports: r.getTransports ? r.getTransports() : [] });
  else Object.assign(out.response, { authenticatorData: b64.enc(r.authenticatorData), signature: b64.enc(r.signature), userHandle: r.userHandle ? b64.enc(r.userHandle) : null });
  return out;
}

export async function login() {
  const { options, challenge } = await post('/auth/passkey/begin');
  const cred = await navigator.credentials.get({ publicKey: requestOptions(options) });
  await post('/auth/passkey/finish', JSON.stringify(toJSON(cred)), { 'X-Challenge': challenge });
}

export async function register(name) {
  const { options, challenge } = await post('/me/passkeys/begin');
  const cred = await navigator.credentials.create({ publicKey: creationOptions(options) });
  await post('/me/passkeys/finish', JSON.stringify(toJSON(cred)), { 'X-Challenge': challenge, 'X-Passkey-Name': encodeURIComponent(name) });
}
