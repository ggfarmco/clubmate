# App Store screenshots of CLM Companion

Made in the simulator from the demo mode ("Try demo") without its "Demo · sample data" banner (`-storeShots`, a Debug launch argument), light appearance, status bar 9:41, full battery. iPhone shots are portrait, iPad shots landscape.

| Set | Folder | Pixels | Device |
| --- | --- | --- | --- |
| iPhone | `iphone/` | 1206 × 2622 (portrait) | iPhone 18 Pro (class "iPhone with Dynamic Island, medium", the required iPhone class) |
| iPad 13-inch | `ipad/` | 2752 × 2064 (landscape) | iPad Pro 13-inch (M5) |

Sizes checked on Apple's [screenshot specifications](https://developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications) page on 30 Nov 2026. PNG, no alpha.

Shots, in this order: `01-agents` (a session needs you; on iPad the question of a subagent is open), `02-session` (permission request in a transcript), `03-backlog`, `04-doc`, `05-mac` (Mac details).

The word "Claude" is not visible (guideline 5.2): the test runs the demo on a copy of the fixtures in which "Claude" is "Agent" and the agent tile reads "Ag" (`-demoFixtures`, a Debug launch argument).

## Make them again

`AppStoreShotsUITests` (`client/CompanionUITests/AppStoreShotsUITests.swift`) drives the demo and writes the PNGs. It skips without `TEST_RUNNER_APPSTORE_SHOTS`. Use own-named simulators, never a physical device.

```sh
udid=$(scripts/sim.sh up cm-shots-iphone "iPhone 18 Pro")
xcrun simctl status_bar $udid override --time 9:41 --batteryState charged --batteryLevel 100 --cellularBars 4 --wifiBars 3
xcrun simctl ui $udid appearance light
cd client && xcodegen generate --spec companion.yml
TEST_RUNNER_APPSTORE_SHOTS=/tmp/shots/iphone xcodebuild test -project Companion.xcodeproj -scheme Companion -destination id=$udid -parallel-testing-enabled NO -configuration Debug -derivedDataPath ../build/CompanionDerivedData CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual -only-testing:CompanionUITests/AppStoreShotsUITests
```

For iPad use `scripts/sim.sh up cm-shots-ipad "iPad Pro 13-inch (M5)"` and `/tmp/shots/ipad`. Copy the five PNGs into `iphone/` or `ipad/`, check each with `sips -g pixelWidth -g pixelHeight`, and look at them. Remove the simulators with `scripts/sim.sh down <name>`.
