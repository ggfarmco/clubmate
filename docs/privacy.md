# CLM Companion privacy policy

Last updated: 24 December 2026

CLM Companion ("the app") is the iPhone and iPad app of Clubmate, a Mac app that has [its own page](privacy-mac.md). The app shows and controls the Clubmate that runs on your own Mac. This policy tells what data the app sends, where it goes and who can read it.

## Summary

- The app has no account, no analytics, no advertising and no tracking.
- Your sessions, tasks, documents, prompts and voice go from the phone to your own Mac only. Your Mac sends your voice on only if you set it up to (see Data that goes to your Mac).
- We (the Clubmate developers) receive data from the app in one case only: a problem report that you write and send yourself.

## Data that goes to your Mac

The app connects to the Macs that you paired by a QR code. It sends to them what you do in the app: prompts, answers, task edits, files you attach, and the audio when you use the microphone. Your Mac turns speech into text on the Mac, or through ElevenLabs if you picked an ElevenLabs model there with your own ElevenLabs key; then your Mac sends ElevenLabs the audio of each phrase and the words of your voice dictionary. If you picked an ElevenLabs voice there, your Mac sends ElevenLabs the text of the answers that it reads aloud. ElevenLabs handles this data under its own terms and your account with it; nothing goes to ElevenLabs unless you add your key on the Mac. What your Mac then does with it (for example, sends a prompt to the AI agent that you set up there) is done by your Mac and your agent's provider, under their terms.

If you put a Factory board on a team server on your Mac, your Mac sends that board to the server that your team runs: the cards, the threads, the decisions with their reasons, the names of the agents and people, and the newest version of the documents that the cards name. The text of your answers to questions stays on your Mac. The people whom you let in and the administrator of that server can read it, and so can the AI agents that these people use on their own Macs. We do not run this server and receive nothing from it. The phone never talks to it; it shows such a board through your Mac.

The app connects to your Mac in one of two ways:

- **Tailscale:** directly over your Tailscale network, which encrypts the traffic between your devices.
- **The Clubmate relay:** when Tailscale is not available, through a relay server that we operate. The data is encrypted end to end between the phone and the Mac, and the relay cannot read it. The relay sees only the name of the Mac's relay account, channel ids, the sizes and times of messages and IP addresses, which it uses to deliver the messages and to limit abuse.

## Notifications

To show notifications when the app is closed, the app gives its Apple push token to your paired Macs. Your Mac sends each notification through the Clubmate relay to the Apple Push Notification service. The relay passes the notification on without storing or logging its text. It keeps a one-way hash (SHA-256) of each push token, with the Mac's relay account, so that only your Macs can push to your devices. When you remove a Mac in the app, the app tells that Mac to stop pushing to it.

## Problem reports

When you send a report from Report a Problem, the app sends it through your Mac to the Clubmate relay, where the developers read it. A report holds what you wrote, the device name and model, the app and iOS version, the app's connection and event logs, and, only if you choose them, the queued messages you typed, a screenshot and your Mac's logs. You see every file before you send it. Reports are not linked to an account. We use them only to fix problems and delete them when we no longer need them. To ask for a report to be deleted, open an issue at https://github.com/ggfarmco/clubmate/issues and give the time you sent it.

## Data on the phone

The app keeps on your phone: the paired Macs and their access tokens (tokens in the iOS Keychain), copies of lists it showed (so they show when you are offline), queued messages that wait for a connection, and settings. Removing a Mac in the app deletes its data. Deleting the app deletes the files; iOS can keep Keychain items after an app is deleted, so to cut a phone off for good, revoke the device on the Mac (Clubmate Settings › iPhone and iPad › Revoke…).

## Permissions

- **Camera:** only to scan the pairing QR code. No image leaves the phone.
- **Microphone:** only while you hold or tap the microphone, or while you keep the voice mode on. In voice mode the phone listens for speech itself and sends only speech (from a third of a second before you speak) to your Mac; silence never leaves the phone. The audio goes to your Mac.
- **Local network:** to reach your Macs over Tailscale.
- **Notifications:** to tell you when an agent needs you.

## Children

The app is not directed to children.

## Changes

We change this policy in this file. The date at the top shows the last change.

## Contact

Open an issue at https://github.com/ggfarmco/clubmate/issues.
