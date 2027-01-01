# Companion on the App Store

How the Companion (`client/Companion`, bundle id `com.clubmate.companion`, team `63N86DZ46V`) goes to TestFlight and the App Store.

## Build

`make companion-archive` runs `scripts/companion-release/build.sh archive`: xcodegen, a Release archive for `generic/platform=iOS` in `build/companion-release/Companion.xcarchive`, then an App Store export (`scripts/companion-release/ExportOptions.plist`, method `app-store-connect`, automatic signing) to `build/companion-release/export/Companion.ipa`, then `scripts/companion-release/check.sh` on the IPA.

- Version: `COMPANION_VERSION` (default `1.0.0`), 1 to 3 integers; `0.0.0-dev` of the Debug builds does not upload. Build number: `COMPANION_BUILD`, default the commit count of `HEAD`, so it goes up with every commit on `main`.
- Signing: the archive signs with Apple Development; the export re-signs with Apple Distribution and an App Store profile. Both need either an Apple ID in Xcode › Settings › Accounts or the App Store Connect API key below (`-allowProvisioningUpdates` with `-authenticationKey*`, cloud-managed certificates). Without either, the export fails with `No Accounts` / `No profiles for 'com.clubmate.companion'`.
- `check.sh` checks: version and build, `CFBundleName` equal to `CFBundleDisplayName`, bundle id, `PrivacyInfo.xcprivacy` in the app, `aps-environment` `production`, `get-task-allow` `false`, no `DebugLaunch` in the binary (the `#if DEBUG` code is out), the asset catalog. The phone picks the push `environment` it sends to the Mac from `embedded.mobileprovision` (`Push.swift`); an App Store build has none and sends `production`.
- `make companion-validate` adds `altool --validate-app`; `make companion-upload` validates and uploads. Both need `ASC_KEY_PATH`, `ASC_KEY_ID`, `ASC_ISSUER_ID` (App Store Connect › Users and Access › Integrations › Keys, role App Manager). Uploading and Submit for Review are the user's call.

## App Store Connect record

Done by hand on 30 Nov 2026: Apple ID 6840999124 ("CM Companion" was taken on the store). My Apps › + › New App: platform iOS, name CLM Companion, primary language English (U.S.), bundle id `com.clubmate.companion`, SKU `clubmate-companion`.

`make companion-store` (the Go tool `scripts/companion-release/asc`, App Store Connect API) fills the rest from `scripts/companion-release/store.json`, the one source of the store texts:

- `make companion-store` (`plan`) reads the record and prints what `apply` would change; it writes nothing.
- `make companion-store ASC_CMD=apply` writes the app info (name, subtitle, privacy policy URL), categories Developer Tools and Productivity, the age rating answers (all none: 4+), the content rights declaration, the version in `version` (copyright, description, keywords, promotional text, support and marketing URLs, and What's New from `whatsNew`, which the first version cannot have, so leave it empty there), App Review details (notes, no demo account), price free (base territory USA), availability in all territories and new ones except those in `excludedTerritories` (now `CHN`: China mainland asks two more compliance forms, security and AI-generated content, before the first submission; user ruling 30 Nov 2026: leave it out for now), and the screenshots in `scripts/companion-release/screenshots/{iphone,ipad}/*.png` (display type from the pixel size; a set whose file names and checksums match is left as is). It writes only what differs, so a second run changes nothing. `apply` deletes the remote screenshots of a changed set before it uploads the new ones, so a failed `apply` leaves a partial or empty set; run `apply` again to repair it.
- `apply` first creates the version in `version` when App Store Connect has none, released after approval. The new version copies the texts, screenshots and App Review details of the last one, so `apply` then writes only what changed, usually What's New. Until then `plan` shows only "version X: none → X, released after approval", since there is nothing yet to compare with; run `plan` again after `apply`.
- `make companion-store ASC_CMD="build 1234"` attaches the processed build 1234 to that version.
- `make companion-store ASC_CMD=submit` submits that version for App Review: it reuses an open review submission (ready for review, or one with unresolved issues after a rejection) or makes one, adds the version and submits it. When App Store Connect refuses, the error names each blocker (`blocker APP_DATA_USAGES_REQUIRED` = App Privacy not published; `PPM.compliance.form.*` = a territory's compliance forms).
- `make companion-store ASC_CMD=status` prints the iOS versions with their state and build, and the review submissions.
- `get PATH` prints the raw JSON of a GET, for example `/v1/apps/6840999124/appInfos`.

It needs `ASC_KEY_PATH`, `ASC_KEY_ID`, `ASC_ISSUER_ID` (as `companion-validate`). The App Review contact comes only from `ASC_CONTACT_FIRST`, `ASC_CONTACT_LAST`, `ASC_CONTACT_PHONE`, `ASC_CONTACT_EMAIL`, never from the repo; an empty one is left as is. The API creates App Review details only with a name and a phone.

The store limits (name and subtitle 30 characters, keywords 100, promotional text 170, description and What's New 4000) are checked when the tool reads `store.json`.

### Hand steps

The API cannot do these; do them in App Store Connect before the first submission:

1. App Review Information › contact name and phone (the user keeps them out of the repo); then run `make companion-store ASC_CMD=apply` with `ASC_CONTACT_EMAIL` set, which writes the email, the notes and "no sign-in required".
2. App Privacy › data types: the answers below, then Publish.

## A new version

1. Set `version` and `whatsNew` in `store.json`.
2. `COMPANION_VERSION=<version> make companion-upload` (more than 10 minutes; the build number is the commit count of `HEAD`).
3. `make companion-store ASC_CMD=apply`, then, when `status` or the upload mail says the build is processed, `ASC_CMD="build <number>"`.
4. `make companion-store ASC_CMD=submit`, then `ASC_CMD=status` shows `WAITING_FOR_REVIEW`.

## App Privacy answers

Matches `client/Companion/PrivacyInfo.xcprivacy` and [privacy.md](privacy.md).

- Data used to track you: none.
- Data collected, not linked to you, purpose App Functionality:
  - **Diagnostics › Other Diagnostic Data**: the logs in a problem report the user sends.
  - **User Content › Customer Support**: the report's text and optional screenshot.
- Not collected: everything the phone sends to the user's own Mac (it is the user's machine, not ours); push notifications, which the relay forwards without storing (Apple counts data as collected only when it is kept longer than needed to serve the request); the relay tunnel, which is end to end encrypted ([tunnel-relay.md](tunnel-relay.md)).

## Export compliance

`Info.plist` sets `ITSAppUsesNonExemptEncryption` to `false`, so App Store Connect does not ask; no `ITSEncryptionExportComplianceCode` and no document upload.

- The app encrypts the relay tunnel end to end (`ClubmateClient/Link/TunnelCrypto.swift`: X25519, HKDF, SHA-256, AES-GCM), beyond HTTPS. Every primitive comes from CryptoKit and the app ships no algorithm code, so it is "encryption limited to that within the Apple operating system" in Apple's [table](https://developer.apple.com/help/app-store-connect/reference/export-compliance-documentation-for-encryption): no documentation. If the dialog shows anyway, the answer to "What type of encryption algorithms does your app implement?" is "None of the algorithms mentioned above".
- US self-classification (30 Nov 2026): mass market, ECCN 5D992.c, License Exception ENC 740.17(b)(1); no CCATS. The primary function is communication, so Note 4 does not release it. The primitives are standard and the handshake is published in [tunnel-relay.md](tunnel-relay.md); keep that page public while the app is in the store. No annual self-classification report (86 FR 16482, 2021), although BIS pages still show one.
- France: décret 2007-663 may ask for an ANSSI declaration one month before supply of cryptology for confidentiality; Apple does not ask for it in the first row. The user decided (30 Nov 2026): release in France, no declaration. No BIS report is sent either.
- Confidence (research, 30 Nov 2026, not legal advice): Apple key `false` about 80 % (a wrong reading leads to a document request from App Review, not a penalty); US classification about 85 %.

## Review notes: voice mode (guidelines 2.5.4 and 2.5.14)

- **2.5.4 (background audio):** `UIBackgroundModes` has `audio`. The app uses it only while the user has turned voice mode on for an agent session: the audio session (`.playAndRecord`, `.voiceChat`) stays active so the agent's spoken answers play and the microphone stays open with the screen locked. The app starts no audio on its own; with voice mode off the audio session is released and the app does not run in the background for audio.
- **2.5.14 (recording):** the user starts voice mode with a visible control in a session (on the iPhone and in a narrow iPad window "+" next to the message field, then Start voice mode; in a wide iPad window the waveform button next to the composer microphone) and the system microphone indicator shows while it runs. While it runs the app shows a full-screen call (iPad: a column) with Mute and End, and a Live Activity on the lock screen and in the Dynamic Island with the same two controls. Voice detection runs on the phone; only audio from 0.35 s before speech until the end of the phrase leaves the phone, and it goes to the user's own Mac. Silence never leaves the phone. Nothing is stored on the phone. The first time, the screen says "The microphone is open while voice is awake, but only speech leaves the phone."
- **Test path for the reviewer:** demo mode has no voice mode; the voice button needs a paired Mac with voice on. The App Review notes in `store.json` (`review.notes`) carry the text above and say that voice mode needs a paired Mac. What's New of 1.2 does not name voice mode (user ruling 18 Dec 2026).

## Screenshots

Required: one iPhone set and one iPad 13-inch set (the app supports iPad). On Apple's [screenshot specifications](https://developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications) page (checked 30 Nov 2026) the required iPhone class is "Dynamic Island, medium" (1179 × 2556 or 1206 × 2622 portrait) and the required iPad class is 13-inch (2064 × 2752 or 2048 × 2732); larger iPhone sizes are optional. Recheck the page before you export.

The five shots of each set are in `scripts/companion-release/screenshots/` (`iphone/` 1206 × 2622 portrait, `ipad/` 2752 × 2064 landscape): agents list with a session that needs you, a transcript with a permission request, backlog, a doc, Mac details. They are made in the simulator from the demo mode by `AppStoreShotsUITests`, not by hand, without the demo banner (the Debug launch argument `-storeShots` hides it); `scripts/companion-release/screenshots/README.md` has the command that makes them again. `make companion-store ASC_CMD=apply` uploads them; a size that is no App Store size stops the tool before it writes. "Claude" is not visible in them (guideline 5.2).

In the demo, documents load nothing from the network: an HTML artifact gets a local-only content security policy when `\.demoMode` is true (`ArtifactScheme.localPolicy`), and a markdown doc always has `img-src data:` and no remote script or connection in its page template.

## Metadata

The texts (name, subtitle, description, keywords, promotional text, URLs, copyright, App Review notes) are in `scripts/companion-release/store.json`; change them there and run `apply`.

- Name: CLM Companion; the name under the icon (`CFBundleDisplayName`) and `CFBundleName` are the same (`CFBundleName` was `$(PRODUCT_NAME)` = "Companion", and App Store Connect refused build 1465 with error 90129, "bundle name or display name that is already taken"). Not "Clubmate …": a live UK mark CLUBMATE (UK00003700040, class 9 software and mobile apps) and class 9 marks in Canada, Japan and Australia; the Mac app keeps its name (user ruling, 30 Nov 2026). No "Claude" in the name, icon or screenshots (guideline 5.2).
- Subtitle: "Your Mac's agents, on the go"; the first text, "Your Mac's agents, on your phone", has 32 characters and App Store Connect allows 30.
- The description and the review notes name "Try demo" and "Exit Demo" of the demo mode (`96e87b191`).
- Attach a short screen recording of the real pairing with a Mac if App Review asks for it.
