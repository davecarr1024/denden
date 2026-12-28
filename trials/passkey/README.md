# Passkey Trial

A throwaway trial for [milestone 0, step 5](../../docs/roadmap.md#milestone-0-watch-it-run).
It is not a part of Denden, and is deleted once the question is answered:

> Can I make a passkey on this laptop and sign an approval with it, so that the
> signature shows that I was verified, and anybody can check it later from public
> data alone?

`serve` shows a page and writes the public key and the approval to a file. `verify` checks that file without a network. Both use only Go's standard
library. The end of v2 should use an established library, as the
[design](../../docs/v2.md#approvals-only-i-can-make) says.

## With An Existing Passkey

Reopen the trial with its saved file. Chrome keeps the passkey. The page uses
the public key already in the file and hides the enrolment button. The trial
refuses to replace that key. Each attempt replaces the last approval in the file,
so use a copy if you want to keep it.

In Chrome, press *Approve this text* three times. Approve the first, cancel the
second and approve the third. Watch for a fresh fingerprint or PIN prompt on
each click. The result alone cannot say which prompt you saw. Enter a PIN only
in Chrome's own prompt.

If the page says no new attempt started, an older file says nothing about that
click. If the outcome is unknown, leave the page open. Check the saved file as
in step 5 and compare the attempt before trying again. A reply can be lost even
after the server has saved the approval.

## At Den's Exact Address

The trial uses a separate port to keep Den running. The site name stays
`localhost`, but the signed origin includes the port. For a later test when
Den's port is free, give `serve` the option `-addr localhost:7373`, open
<http://localhost:7373> and give both offline checkers
`-origin http://localhost:7373`. Keep the original record separate.

## Steps, About Ten Minutes

Den can keep running: the trial has its own port, 7391. The real approvals will use
Den's address, <http://localhost:7373>. The passkey belongs to `localhost` on every
port, so the only difference is the origin that is signed and that the checker
expects.

You need a PIN or fingerprint for unlocking the Chromebook: *Settings, Security and
Privacy, Lock screen and sign-in*. Run everything in the Linux terminal, at the top of
this checkout.

1. **Start the trial,** and open <http://localhost:7391> in Chrome. Type `localhost`,
   not a number.

   ```bash
   go run ./trials/passkey serve ~/passkey-trial.json
   ```

2. **Enrol.** Press *Enrol a passkey*. Note where Chrome offers to save it, what it
   asks for (fingerprint, PIN, or password), and whether Chrome can find the key by itself.
   Write the start of the fingerprint of the public key on paper, and keep all of it
   for step 5.
3. **Approve.** Press *Approve this text*. The text gets a new `attempt` line, and
   Chrome must ask for your finger or PIN **again**. The page should say `VALID`,
   `user verified: yes`, and that this laptop signed. Note the line `copies of key`.
4. **Try to do without you.** Press *Approve this text* again and cancel. The page
   must say `FAILED`. Then approve once more, if you can with the other method, PIN
   instead of finger. Stop the trial with Ctrl-C, but leave the page open.
5. **Check it offline,** with the fingerprint of the public key. The first command
   must say `VALID` and show the same `attempt` line as the page. The second, about a
   changed answer, must say `REFUSED`.

   ```bash
   go run ./trials/passkey verify -key FINGERPRINT ~/passkey-trial.json
   sed '/"statement"/s/yes/no/' ~/passkey-trial.json > ~/passkey-changed.json
   go run ./trials/passkey verify -key FINGERPRINT ~/passkey-changed.json
   ```

6. **Check it on another computer.** Copy `passkey-trial.json` there, and run the first
   command of step 5 in a checkout of this branch. If it has no Go, build the program
   here for it, for example for a Mac, and copy that too:

   ```bash
   GOOS=darwin GOARCH=arm64 go build -o ~/passkey ./trials/passkey  # here
   ./passkey verify -key FINGERPRINT passkey-trial.json             # there
   ```

7. **Record what Chrome knows.** Note whether “Denden trial” appears in the
   password manager. Count the key as discoverable if Chrome reported **yes**
   to “Can Chrome find this key by itself?” at enrolment. **No** means it
   needs its ID. **Unknown** leaves this open, even if you see it listed.
   Keep the key for any further attempts. Delete only the trial key when done.

Do not commit the file. It holds no secret, but it is yours.

## What The Result Means

| Result | For the design |
| --- | --- |
| Steps 3, 5, and 6 say `VALID` with the right `attempt`, the changed text is refused, and Chrome asked for you at every approval | **Yes.** The end of v2 can be built as designed. |
| The same, but `copies of key` says *allowed* | Synced keys are allowed for now. Another device with a synced copy could sign too. Eligibility says nothing about whether the key was synced or where. |
| The page says Chrome cannot find the key by itself | **Yes, with a decision:** the page can supply its ID at approval, but the key needs its own handling. Record visibility in the password manager separately. |
| `VALID`, but the page says `NOT THIS LAPTOP` | No answer about this laptop. Approve again here. |
| `REFUSED: the person was not verified` | **No** for this kind of passkey: it proves a touch, not you. |
| `VALID`, but Chrome did not ask for you | **No.** The mark cannot be trusted here. |
| Enrolling works, but approving fails each time, and you did not cancel | **No** for this laptop's own passkeys: one that cannot sign is no use. |
| `FAILED while Chrome made the passkey` | If you cancelled or waited too long, it proves nothing: try again. If Chrome refuses each time, also after a PIN is set, **no** for this laptop's own passkeys. A phone or a security key is the next thing to try. |
| `FAILED while the trial` did something, or valid here and refused on the other computer | A fault of the trial, not an answer. |

If anything fails, keep the exact words on the page.

## What It Does Not Show

- **Which method was used.** The signature has one mark for "verified". It does not
  tell a finger from a PIN or a password.
- **That a real passkey made it.** A program can make a key of its own and set the
  mark. The proof is only as good as the moment of enrolling, and the fingerprint
  that you noted then.
- **Which device signed.** Chrome tells the page, but does not sign it, so it is not
  in the file and not part of `VALID`.
- **That the page was honest.** Any program that serves `localhost:7391` can ask for a
  signature, and Chrome names only the site, `localhost`.

## What The Documentation Says

Read on 2026-12-27.

- **`localhost` works without HTTPS, on any port.** The site name (RP ID) has no
  scheme or port, and `http://localhost:8000` is the standard's own example:
  [WebAuthn, RP ID](https://www.w3.org/TR/webauthn-3/#rp-id),
  [Chromium](https://chromium.googlesource.com/chromium/src/+/main/content/browser/webauth/origins.md),
  [MDN, secure contexts](https://developer.mozilla.org/en-US/docs/Web/Security/Secure_Contexts).
  `127.0.0.1` is a secure context too, but not a valid site name.
- **The port matters only to the checker.** The signed data holds the full address
  with its port, and the checker should compare it exactly:
  [validating the origin](https://www.w3.org/TR/webauthn-3/#sctn-validating-origin).
- **If the address changes later:** with another port the passkey still works, and the
  checker must be told the new address, and the old one for old approvals. With
  another name it cannot be used, and a new one is needed. Sharing one between names
  needs a file at `https://` on the old name, which `localhost` cannot offer:
  [related origins](https://www.w3.org/TR/webauthn-3/#sctn-related-origins).
  Old approvals can always be checked.
- **ChromeOS** asks for the PIN or fingerprint that unlocks the Chromebook, which must
  be set up first:
  [Chromebook help](https://support.google.com/chromebook/answer/10364515).
  Google says that Chrome on ChromeOS saves passkeys in Google Password Manager,
  which syncs them:
  [supported environments](https://developers.google.com/identity/passkeys/supported-environments),
  [from ChromeOS 129](https://support.google.com/chrome/answer/13168025).
  [passkeys.dev](https://passkeys.dev/docs/reference/chromeos/) says that ChromeOS cannot
  create passkeys. This trial settles it.
- **Asking for verification:** with `required`, the request fails if the person cannot
  be verified: [web.dev](https://web.dev/articles/webauthn-user-verification).
- **Chrome reaches the Linux container** through `localhost`, for every port from 1024
  except 2222 and 5355:
  [ChromeOS port forwarding](https://new.chromium.org/chromium-os/developer-library/reference/security/port-forwarding).

## Tests

`go test ./trials/passkey` uses keys made in Go, and the W3C's own
[examples](https://www.w3.org/TR/webauthn-3/#sctn-test-vectors). No test here runs the
page in a browser.
