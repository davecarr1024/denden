// Uses the owner's passkey: it makes one, and signs a yes or a start with it. The browser asks for
// the fingerprint, face, or PIN, which no page sees.
"use strict";

const toBase64 = (buffer) => btoa(String.fromCharCode(...new Uint8Array(buffer)));
let signing = false;

// Before live.js sees a yes to the owner's question, it is signed. A start is too, on the
// page that stops Denden, which has no words.
document.addEventListener("submit", async (event) => {
  const form = event.target;
  const button = event.submitter;
  const statement = form.querySelector("#statement");
  if (!statement || !["yes", "start"].includes(button?.value)) return;
  const words = form.elements.text?.value.trim();
  if (form.elements.signature.value && !words) return; // Signed already.
  event.preventDefault();
  event.stopImmediatePropagation();
  if (signing) return;
  const status = form.querySelector("#send-status");
  if (words) {
    status.textContent = "A yes is to exactly what is shown. Send your words instead, or clear them.";
    return;
  }
  signing = true;
  status.textContent = "Waiting for your passkey…";
  try {
    const challenge = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(statement.textContent));
    const { response } = await navigator.credentials.get({ publicKey: { challenge, userVerification: "required" } });
    form.elements.client_data.value = toBase64(response.clientDataJSON);
    form.elements.authenticator_data.value = toBase64(response.authenticatorData);
    form.elements.signature.value = toBase64(response.signature);
    status.textContent = "";
    form.requestSubmit(button);
  } catch (error) {
    status.textContent = `Nothing was sent, because your passkey was not used (${error.name}).`;
  }
  signing = false;
}, true);

document.addEventListener("click", async (event) => {
  if (event.target.id !== "make-passkey" || signing) return;
  signing = true;
  const status = document.getElementById("passkey-status");
  status.textContent = "Waiting for you…";
  try {
    const { response } = await navigator.credentials.create({ publicKey: {
      rp: { name: "Denden" },
      // A new id each time, so that no other passkey is replaced.
      user: { id: crypto.getRandomValues(new Uint8Array(16)), name: "Denden's owner", displayName: "Denden's owner" },
      // Not checked: a new key proves nothing until the project's standards name it.
      challenge: crypto.getRandomValues(new Uint8Array(32)),
      pubKeyCredParams: [{ type: "public-key", alg: -7 }], // ES256
      authenticatorSelection: { residentKey: "required", userVerification: "required" },
      attestation: "none",
    } });
    document.getElementById("passkey-key").textContent = toBase64(response.getPublicKey());
    document.getElementById("passkey-made").hidden = false;
    status.textContent = "Your passkey is ready.";
  } catch (error) {
    status.textContent = `No passkey was made (${error.name}).`;
  }
  signing = false;
});
