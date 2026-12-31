# Materials of a session, iPhone and iPad

Source: `client/Companion/Plugins/Agents/MaterialsView.swift`, `SessionDetailView.swift` (button), `client/ClubmateProtocol/Sources/ClubmateProtocol/SDUIAccessors.swift` (`SDUIMaterial`, `MaterialSection`), `plugins/agents/materials.go`, `rules_materials.go`.

| Today | Place |
|---|---|
| Opens from the Materials button of the session | iPhone: sheet, half height, pull up for full. iPad: popover at the button, 400 x 540 pt |
| Title "Materials", centred; "Done" at the right | Bar of the sheet |
| Sections in this order: "Needs you · ‹n›", "Decisions · ‹n›", "Documents · ‹n›". An empty section is not there | List |
| Row: round icon of 28 pt (a document, or a check mark for a decision), title, then the second line in Footnote caption ink, then an arrow. Each text has two lines at most | Section |
| Needs you holds waiting documents (second line: folder, "shop / docs") and ask documents ("2 questions for you", or the line that asks to write why). The icon is on an amber ground and there is no time | Section, all rows |
| Decisions: title is the answer; second line is the question, "Open items · ‹task›", "Closed from your message · ‹task›" or "‹document› · Ask in a doc", then the time | First 3 |
| Documents: title, then folder and time, newest first | First 2 |
| Time: the hour today, the day before today | End of the second line |
| "Show ‹n› more" opens the rest of the section; no way to fold it again | End of Decisions and of Documents |
| Tap on a document: closes the sheet and opens the page. Tap on an ask document: opens it | Row |
| Tap on a decision: closes the sheet and scrolls the chat to its message | Row |
| Hold a document: "Show in chat", only when its message is known. A decision has no menu | Row |
| **File deleted**: second line "The file is gone", title in caption ink. A tap goes to its message; without a message the row is off and has no arrow | Row |
| **Decision with no message**: second line "The message is no longer in the history", row off, no arrow | Row |
| **Empty**: "No Materials", document icon | Centre |
| **Offline, nothing kept**: "Materials unavailable", Wi-Fi icon. With a kept copy the list shows, with no word about its age | Centre |
| **Refused**: the reason as plain text. **Loading**: spinner | Centre |
