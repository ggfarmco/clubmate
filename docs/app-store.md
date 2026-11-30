# Companion on the App Store

How the Companion (`client/Companion`, bundle id `com.clubmate.companion`, team `63N86DZ46V`) goes to TestFlight and the App Store.

## Build

`make companion-archive` runs `scripts/companion-release/build.sh archive`: xcodegen, a Release archive for `generic/platform=iOS` in `build/companion-release/Companion.xcarchive`, then an App Store export (`scripts/companion-release/ExportOptions.plist`, method `app-store-connect`, automatic signing) to `build/companion-release/export/Companion.ipa`, then `scripts/companion-release/check.sh` on the IPA.

- Version: `COMPANION_VERSION` (default `1.0.0`), 1 to 3 integers; `0.0.0-dev` of the Debug builds does not upload. Build number: `COMPANION_BUILD`, default the commit count of `HEAD`, so it goes up with every commit on `main`.
- Signing: the archive signs with Apple Development; the export re-signs with Apple Distribution and an App Store profile. Both need either an Apple ID in Xcode › Settings › Accounts or the App Store Connect API key below (`-allowProvisioningUpdates` with `-authenticationKey*`, cloud-managed certificates). Without either, the export fails with `No Accounts` / `No profiles for 'com.clubmate.companion'`.
- `check.sh` checks: version and build, bundle id, `PrivacyInfo.xcprivacy` in the app, `aps-environment` `production`, `get-task-allow` `false`, no `DebugLaunch` in the binary (the `#if DEBUG` code is out), the asset catalog. The phone picks the push `environment` it sends to the Mac from `embedded.mobileprovision` (`Push.swift`); an App Store build has none and sends `production`.
- `make companion-validate` adds `altool --validate-app`; `make companion-upload` validates and uploads. Both need `ASC_KEY_PATH`, `ASC_KEY_ID`, `ASC_ISSUER_ID` (App Store Connect › Users and Access › Integrations › Keys, role App Manager). Uploading and Submit for Review are the user's call.

## App Store Connect (once, by the user)

1. My Apps › + › New App: platform iOS, name, primary language English, bundle id `com.clubmate.companion` (Xcode's automatic signing already registered it in the team), SKU `clubmate-companion`.
2. App Information: category Developer Tools, secondary Productivity; age rating questionnaire: all "None" → 4+.
3. Pricing: free. Availability: all countries.
4. App Privacy: privacy policy URL `https://github.com/ggfarmco/clubmate/blob/main/docs/privacy.md`; data types below.
5. Export compliance: below.

## App Privacy answers

Matches `client/Companion/PrivacyInfo.xcprivacy` and [privacy.md](privacy.md).

- Data used to track you: none.
- Data collected, not linked to you, purpose App Functionality:
  - **Diagnostics › Other Diagnostic Data**: the logs in a problem report the user sends.
  - **User Content › Customer Support**: the report's text and optional screenshot.
- Not collected: everything the phone sends to the user's own Mac (it is the user's machine, not ours); push notifications, which the relay forwards without storing (Apple counts data as collected only when it is kept longer than needed to serve the request); the relay tunnel, which is end to end encrypted ([tunnel-relay.md](tunnel-relay.md)).

## Export compliance

The app encrypts the relay tunnel itself (CryptoKit: Curve25519, AES-GCM, `CompanionKit/TunnelCrypto.swift`), beyond HTTPS. `ITSAppUsesNonExemptEncryption` is therefore not set to `NO` in `Info.plist`; App Store Connect asks on the first build. The answers depend on a legal reading (mass-market encryption under EAR 5D992 / 740.17(b)(1), and the French declaration), which is the user's decision; once made, set the key in `Info.plist` so later builds do not ask.

## Screenshots

Required: one iPhone set and one iPad 13-inch set (the app supports iPad). Check the current sizes on Apple's [screenshot specifications](https://developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications) page before you export. They are made in the simulator from the demo mode, not by hand.

## Metadata

The description and the review notes below name "Try demo" and "Exit demo". They are true only after the demo mode (backlog #1055, branch `feat/companion-demo-mode`) is in `main`; do not paste them into App Store Connect before that.

- Name: Clubmate Companion (fallback if taken: Clubmate Remote). No "Claude" in the name, icon or screenshots (guideline 5.2).
- Subtitle: Your Mac's agents, on your phone
- Keywords: agents,ai,coding,mac,remote,backlog,developer,terminal,worktree,notifications
- Promotional text: Answer your coding agents from anywhere: approve a step, reply to a question, start a task.
- Description:

  Clubmate Companion is the iPhone and iPad app of Clubmate, the workshop for coding agents on your Mac.

  When an agent on your Mac needs you, your phone tells you. Read what it did, answer its question, approve a step or send it a new prompt, with your keyboard or your voice. Look at the backlog, start a task, read the project's docs and wiki.

  The phone connects only to the Macs you pair with a QR code, over Tailscale or through the Clubmate relay with end-to-end encryption. No account, no tracking.

  Needs Clubmate on a Mac: https://github.com/ggfarmco/clubmate. Try the app without a Mac: tap Try demo on the first screen.
- Support URL: `https://github.com/ggfarmco/clubmate/issues`. Marketing URL: `https://github.com/ggfarmco/clubmate`.

## App Review notes

Paste into App Review Information › Notes:

> Clubmate Companion is the remote for Clubmate, a free Mac app (https://github.com/ggfarmco/clubmate, releases on GitHub). The phone pairs with the user's own Mac by a QR code that the Mac app shows, and connects over Tailscale or through our relay.
>
> To review without a Mac: on the first screen tap "Try demo". The app then runs against built-in sample data that shows every screen: agent sessions and their transcripts, the backlog, docs and the wiki. Nothing leaves the phone in demo mode. Tap "Exit demo" to return.
>
> Sign-in: none; the app has no accounts.
> NSAllowsArbitraryLoads: the app talks HTTP to the user's own Mac on the Tailscale network (100.64.0.0/10 addresses and *.ts.net names), where WireGuard encrypts the traffic; the relay path uses HTTPS.
> Microphone: voice prompts; the audio goes to the user's Mac, which transcribes it. Camera: scanning the pairing QR code only.

Sign-in information: "no sign-in required". Attach a short screen recording of the real pairing with a Mac if review asks for it.
