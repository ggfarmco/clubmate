# Screen passports

A passport lists what one screen has today: each element, action and state that the user can reach, and its place. A redesign starts from the passport, so nothing goes away by accident. It does not say how the screen looks (the registry has the pictures) or why (`features/<slug>/rules.md` has the decisions).

- One file per screen, `<screen>.md`: a line `Source:` with the files it was read from, then the table `Today | Place`. When the devices differ, the row says so.
- Write it from the code, not from a mockup or from memory. Read also what replaces a part in another state: closed, empty, offline, failed, waiting for the user. When the code and the passport differ, the code is right: fix the passport.
- A screen gets its passport when a design first touches it. There is no need to write one for a screen that nobody changes.
- A change that adds, removes or moves something on a screen that has a passport updates the passport in the same commit.
- A key in brackets, as in Cancel (⎋), is the key of the action. It is not text on the button: on the Mac no button prints its key, its tooltip names it.
- Placeholder names only, as everywhere in the repo.
