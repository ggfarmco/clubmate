# Connecting to another computer: rules (decided 25 Dec 2026)

Source of truth for the build of invitations, people, rights and the Connections page on the Mac, the iPhone and the iPad. The boards are the `.dc.html` files here, `boards.json` is their page. Rejected directions are in `rounds/`: A, B, C (round 1) and D1 without headings, D2, board settings (round 2).

## Decisions

| Decision | Source |
|---|---|
| People, invitations, the approval of a request, rights and removal are in the settings of the workspace, on a page People below Folders. A board has no settings for access | user |
| People shows everybody who can enter the workspace, the owner with their own devices first, and which of their devices are connected now (1 Jan 2027). An admin sees only whether the owner is connected | user |
| Rights are two parts: across the workspace, and per board. A preset (Observer, Participant, Developer) fills them; each can be changed, and the preset then says "Modified" | user |
| On a board only roles are given. A role given to a person who does not see the board gives the access in the same step, after a warning | user |
| Connections replaces Devices: one list, the same rows, two headings, one button Open invitation… for every invitation | user |
| The workspace switcher keeps its tiles, with the computer's name under each | user |
| No relay for the Mac and no remote terminal in the first version; the Terminals section exists only for a local workspace | user |
| The invitation may leak: it never encrypts anything, it only lets both sides agree once on keys. Traffic is always encrypted | user |

## People (workspace settings)

- Boards: `People`, `People-Invite`, `People-Request`, `People-Access`, `iPhone-Request`.
- Across the workspace: Read code and sessions, Run agents, Merge changes, Manage people and settings. Per board: View cards, Post and decide, Edit the workflow. Boards: All or These.
- With Run agents on, the warning stands under it: agents run commands, so the person can read and change everything the owner's account can.
- An invitation for another person: one use, 24 h, a link or a QR code. It opens a request, not access.
- The request comes to Needs you on the Mac and the phone. Both sides show the same 12 characters; the person reads them aloud on a call and the owner presses "Codes match · Allow" or "Refuse". There is no button that copies the code.
- An edit shows what changes before Save.
- "Remove from <workspace>…" removes the person from this workspace on every device. The dialog names the other workspaces of this computer that they keep, says that the owner gets their pending requests, that their sessions stop after the current turn, and that copies and programs outside Clubmate cannot be recalled.

## Role on a board

Board: `Board-Role`. Team lists the people of the workspace. For a person with no access to the board, the panel says so, and "Assign and give access" gives the role with View cards and Post and decide on this board. Other rights do not change.

## Connections (app settings)

- Boards: `Connections`, `Connections-Empty`, `Connections-Join`, `Connections-Waiting`, `Connections-OwnDevice`, `Connections-ThisMac`, `iPhone-Join`, `Pair-Mac-Server-iPhone`.
- "Who can use this Mac": the row's name is the person and their device. Own devices have Revoke…; another person's row leads to People of their workspace.
- "Computers I use from this Mac": the row's name is the other computer, below it the access; the action is Disconnect….
- Invite my device: one use, 5 min, the owner's rights in all workspaces, no code to compare. It says to keep it private.
- Before a request is sent, the page shows who invites, the computer, the workspace and the rights.
- This Mac, folded at the bottom: allow connections, Tailscale, an HTTPS address. The invitation holds both addresses and Clubmate uses the first that answers. Push to phone is below it.
- On a server the invitation for an own device is made in its terminal.
- The relay stays for phones only, as a fallback when Tailscale is not available.

## States

- `Workspaces`: after the approval the workspace is one more tile; on the iPad a row with the computer's name.
- `Offline`: the last data stay on the screen, dimmed, with "No connection to <computer> since <time>" and Retry.
- `Invitation-Errors`: used, expired, this app too old, the other computer too old. Each says what to do next.
- `Remove`: Revoke, Disconnect and Remove, each with what is lost and what stays.

## Not drawn

- An action that this computer or this connection does not support, apart from the missing Terminals section.
- The list of rights is the proposal of the boards; the core defines them in stage 2.
- Live connections, the QR scan and the check of rights are not built.
