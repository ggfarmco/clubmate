**This is a beta.** It is a build of a change that is not in the main version of Clubmate yet. Clubmate does not offer it as an update: install it only if you want to try the change early.

**Before you install it**
- The Companion from the App Store (1.0 to 1.3) does not work with this beta. It asks you to update Clubmate on this device. Do not install the beta if you need your iPhone or iPad with Clubmate.
- If you test on an iPhone or iPad, install the Companion of the same beta. A Companion of an earlier beta cannot confirm this Mac.
- If your iPhone or iPad was paired with this Mac, Settings › Connections asks you to confirm the Mac. That needs a Companion of the same beta, which is not in the App Store. From this beta on it works through the Clubmate relay too, without Tailscale.
- Make a copy of your data. Quit Clubmate, run `/Applications/Clubmate.app/Contents/Resources/bin/clubmate core stop` in Terminal, then copy the folder `~/Library/Application Support/clubmate`.
- The installation stops the agents that work at that time.

**Go back to 0.0.193**
1. Quit Clubmate and run the same `core stop` command.
2. Put the copy of your data back in its place. What you did in the beta is not in the copy.
3. Install the `.dmg` of [Clubmate 0.0.193](https://github.com/ggfarmco/clubmate/releases/tag/v0.0.193).
4. Pair your iPhone and iPad again.

The next main version of Clubmate replaces the beta as an ordinary update.
