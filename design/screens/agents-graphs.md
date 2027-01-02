# Agents · Graphs

Source: plugins/agents/graphs/{view,nodeview,stepview,trustview}.go, Companion/Plugins/Agents/RunDetailView.swift

| Today | Place |
|---|---|
| "How graphs work", then the group Graphs with its count, then the group Runs with its count; no group Runs with no runs. One scroll for all | Mac, iPhone, iPad. On the Mac it is one list: ↑ and ↓ go through both groups, ↩ opens the row |
| Inspect a node or move on iPhone or iPad | The title follows the graph or run while details are open and after closing them |
| Definitions, broken files, trust warnings, help and grouped runs with status | Mac: workspace settings. iPhone and iPad: More › Graphs, on the iPad with the picked graph beside the list. A run opens also from Agents |
| Description, path, diagram, node details and close, review trust, confirm or cancel | Definition. Invalid file shows the error. A changed file needs review again |
| Input and Run (⌘ Return), starting and failure | Definition footer |
| Progress, path, move, edge, session and turn, step output and full output | Run detail. Select a step to inspect its command, directory, result and timing |
| Approve or refuse a step, continue at the cap, stop, resume, remove | Run controls by status. Phone also has rerun |
| Permission of a step: "Run a command?", the command, "‹step› · a step of ‹run›", Allow once, Always allow (only in the main checkout, with a plain command), Reject | Card on the run page, Mac, iPhone and iPad; also on the page of a gate, for a landing whose run waits |
| "in ‹folder› · the main checkout · not in the allow list · Reject ends the step with error · rejected" | Muted text under that card. No folder when the step runs at the root of the run's folder; the path from that root when it runs below it; the whole path when it runs outside it. "the main checkout" only when it runs exactly there |
| **A command step runs**: "Open ‹step› output in ‹editor›" (main button, Mac only) and Stop run. On iPhone and iPad Stop run alone | Run header |
| "Full output in ‹editor›" of a step | Step details, Mac only. iPhone and iPad show the tail of the output |
| Answer a step or continue an edge on Mac or phone | The answer applies only to the displayed pass. A later pass asks again. |

On Mac, choose **Run graph** in ⌘K to open Graphs in workspace settings. On an untrusted definition, ⌘↩ opens the review sheet. Esc and Return both cancel locally. In the sheet, ⌘↩ confirms the reviewed version. After a successful confirmation the list and definition refresh and Run replaces Trust. A changed definition still requires a new review.

On Mac, open a run in Agents and select a node. Press H and choose its completed turn in History. The transcript opens at the user message for that turn. Scrolling continues in the same session and keeps its draft.
