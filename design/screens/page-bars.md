# Bars and scrolling of pushed pages, iPhone and iPad

Source: `client/Companion/App/{PageBarModifier,RootView,Navigation}.swift`; `client/Companion/SDUI/{Content,PageHeader,PageFrame,Containers,ScreenPage}.swift`; `client/Companion/Plugins/Agents/{SessionBar,SessionDetailView}.swift`.

No page hides its bar on scroll, and a tap on the text changes no bar.

| Page | Bar | Tab bar at the bottom |
|---|---|---|
| Backlog, the model | Large title that folds into the bar (system) | Shrinks on scroll down (system) |
| Wiki page, document | Whole title and caption in the page; one line each in the bar after they left it | Shrinks |
| HTML document | iPhone: large title that folds. iPad: title in the page | Shrinks |
| Ask doc | "Ask doc", fixed | No |
| Session | Title, state, place and time, fixed; its other facts in rows under it | No |
| Factory card, its Details and its other pages | At the left: the number with "Epic #…", under it the state and the name of the board; the title stands in the page. Details has its own name there | No |
| Factory board | Fixed, with tabs | Yes |
| Queue of open items | "Open · N items in N sessions" after the title has scrolled off; Send answers in a bar at the bottom | No; yes when nothing is open |
| Journal, history, reports, other pushed pages with a scroll | Title | Yes, unless a question is open |
| Decision (Needs you as a page) | Back, title, Later | No |

| Today | When |
|---|---|
| Buttons at the bottom (Send answers, the answers of a Factory page and of a decision, the buttons of a form) stand on no ground and under no line: each is glass, the page goes on under them to the end of the screen and the system blurs it. A button that is off keeps its glass, only its label is grey | all pages with such buttons |
| The same foot with words in it (a note, an error, a field) is one glass card with plain buttons in it | form, decision |
| Reading View, ⌃⌘F and the menu bar: no bars, no list column | iPad, by the user only |
| Bar hidden while typing on a landscape iPhone with waiting messages, or offline with accessibility text | session |
| A page that is shorter than the screen moves a little under the finger and comes back; a pull past the end does not bring its title into the bar | all |
| A turn of the device keeps the text that was at the top | all, not an HTML document |
