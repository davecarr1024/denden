'use strict';

const enrol = document.getElementById('enrol');
const approve = document.getElementById('approve');
const result = document.getElementById('result');

const toBase64 = (buffer) => btoa(String.fromCharCode(...new Uint8Array(buffer)));
const fromBase64 = (text) => Uint8Array.from(atob(text), (c) => c.charCodeAt(0));

async function send(path, body) {
  const response = await fetch(path, {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify(body),
  });
  const text = await response.text();
  if (!response.ok) throw new Error(text);
  return text;
}

// The step that a button's work has reached, to name it if it fails.
let step;

// Runs one button's work, and shows the browser's own words if it fails: they are
// a result of the trial.
function onClick(button, work) {
  button.addEventListener('click', async () => {
    enrol.disabled = approve.disabled = true;
    result.textContent = 'Waiting for you...';
    try {
      result.textContent = await work();
    } catch (error) {
      // Browsers do not tell a cancelled request from some that they could not serve.
      const cancelled = error.name === 'NotAllowedError' ? ' (cancelled, too late, or not possible)' : '';
      result.textContent = `FAILED while ${step}${cancelled}: ${error.name}: ${error.message}`;
    }
    enrol.disabled = false;
    approve.disabled = !approve.dataset.credential;
  });
}

onClick(enrol, async () => {
  step = 'Chrome made the passkey';
  const credential = await navigator.credentials.create({publicKey: {
    rp: {id: 'localhost', name: 'Denden trial'},
    // A new id each time, so that no other passkey for localhost is replaced.
    user: {id: crypto.getRandomValues(new Uint8Array(16)), name: 'Denden trial', displayName: 'Denden trial'},
    // Not checked: a new key proves nothing by itself, and is trusted because the
    // owner made it.
    challenge: crypto.getRandomValues(new Uint8Array(32)),
    pubKeyCredParams: [{type: 'public-key', alg: -7}], // ES256
    // This laptop's own passkeys, not a phone or a security key.
    authenticatorSelection: {
      authenticatorAttachment: 'platform',
      residentKey: 'preferred',
      userVerification: 'required',
    },
    attestation: 'none',
    extensions: {credProps: true},
  }});
  const id = toBase64(credential.rawId);
  const key = toBase64(credential.response.getPublicKey());
  step = 'the trial saved the public key';
  const text = await send('/key', {credentialId: id, spki: key});
  approve.dataset.credential = id;
  const discoverable = credential.getClientExtensionResults().credProps?.rk;
  const answer = {true: 'yes', false: 'no, only a key for this page'}[discoverable] ?? 'Chrome does not say, so probably not';
  return `${text}\nA real passkey, which Chrome can find by itself: ${answer}`;
});

onClick(approve, async () => {
  step = 'the trial began a new attempt';
  document.getElementById('statement').textContent = await send('/attempt', {});
  step = 'Chrome asked for your approval';
  // The challenge comes from the text on the page, and never from the server, so
  // what is read and what is signed cannot differ.
  const statement = document.getElementById('statement').textContent;
  const challenge = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(statement));
  const {response, authenticatorAttachment} = await navigator.credentials.get({publicKey: {
    challenge,
    rpId: 'localhost',
    allowCredentials: [{type: 'public-key', id: fromBase64(approve.dataset.credential)}],
    userVerification: 'required',
  }});
  step = 'the trial checked the approval';
  const text = await send('/approval', {
    statement,
    clientDataJSON: toBase64(response.clientDataJSON),
    authenticatorData: toBase64(response.authenticatorData),
    signature: toBase64(response.signature),
  });
  // The browser says this, and it is not signed: a hint for the owner, no proof.
  const where = authenticatorAttachment === 'platform'
    ? 'this laptop'
    : `NOT THIS LAPTOP, or not known. Chrome says: ${authenticatorAttachment ?? 'nothing'}`;
  return `${text}\nSigned by (not proven): ${where}`;
});

approve.disabled = !approve.dataset.credential;
