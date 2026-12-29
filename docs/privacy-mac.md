# Clubmate for Mac privacy policy

Last updated: 24 December 2026

This page tells what Clubmate for Mac sends from your Mac, where it goes and who can read it. The iPhone and iPad app has [its own page](privacy.md).

## Summary

- Clubmate has no account and no advertising. Your projects, sessions, tasks and documents stay on your Mac, except a Factory board that you put on a team server and what the table below lists.
- By default Clubmate sends us (the Clubmate developers) nothing about how you use it. You can turn on Send speed data in Settings › Privacy; it is off until you do.
- The AI agents that you run send their prompts to their own providers, with your own login. Clubmate starts them and is not between you and them.

## Speed data

Clubmate times how long the app takes to start, to open screens and sessions, and to react to a click or a key. It keeps this in one file for each day, on this Mac, for 90 days, also when sharing is off. With Send speed data on, it sends us the file of each full day that begins after you turned it on.

**What we receive**

- For each action, how many times it took how long. For example: 12 session switches took 83–91 ms. The names of the actions are a [fixed list](../pkg/metrics/actions.json).
- How many clicks and keystrokes there were in each range of time. Never which key, which button or what text.
- How many times you left a screen before it loaded, and how many times a screen did not load within a minute.
- The Clubmate version, the main version of macOS, the chip generation (such as M5) and four levels of system load.
- The date, in UTC, and a random ID that links the days of one Mac.

**What we never receive**

Text, key names, file paths, project, session or Mac names, the time of day or the order of your actions.

**See it yourself.** Settings › Privacy › Daily data shows the exact text of the latest full day, before and after you turn sharing on.

**Who can see your IP address.** Our server uses it in memory to limit abuse. It does not write it to a file or a log with this data. The server is at a hosting company, exe.dev, whose proxy takes the connection and so sees the address.

**How long we keep it.** The server deletes each day 90 days after its date. It keeps the days without the random ID; the file name is a one-way hash of the ID.

**Turn it off.** Clubmate then stops at once and deletes the random ID from this Mac. Days that were already sent stay on the server until their 90 days are over. We can't delete them sooner, because we can't tell which ones are yours. If you turn sharing on again, you get a new ID.

We use this data only to find what became slower or faster in Clubmate. We do not sell or share it.

## What else leaves your Mac

| When | What goes out | To |
|---|---|---|
| Once a day | A check for a new version, with no profile of your Mac | GitHub |
| You install an agent, or a feature that needs a download (a speech model, VS Code, a language server) | The download request | npm, Hugging Face, Microsoft or the site of that tool |
| You use an agent | What that agent sends: your prompts, the files it reads, the output of its commands | The provider of the agent, with your login |
| You start a session with Claude | The first 2,000 characters of the first prompt once more, to label the kind of work | Anthropic, with your Claude login |
| You dictate, or use the voice mode | The recognised text, to clean it up, and the texts that are read aloud, to shorten them | Anthropic, with your Claude login |
| You picked an ElevenLabs model or voice and added your key | The audio of your phrases and your voice dictionary, or the text that is read aloud | ElevenLabs, with your key |
| You allow connections to this Mac | Your sessions and tasks, for your own phone, encrypted end to end. The relay can't read them. It sees sizes, times and IP addresses | The Clubmate relay |
| A notification goes to your phone | Its title and text. The relay passes them on and does not store or log them | The Clubmate relay, then Apple |
| You put a Factory board on a team server | That board: see [A board on a team server](#a-board-on-a-team-server) | The server that your team runs |
| You send a problem report | What you wrote and the files in the report. You see each file before you send it | The Clubmate relay, where we read it |

Speech is turned into text on this Mac unless you pick an ElevenLabs model. What your agents, plugins of others, terminals and web pages send is up to them.

## A board on a team server

Factory boards stay on this Mac until you move one to a team server. From then on your Mac sends that board to the server, and each change of it.

- **What goes out:** the cards, the threads, the decisions with their reasons, the names of the agents and people, and the newest version of the documents and images that the cards name.
- **What stays:** the text of your answers to questions, older versions of documents, the sessions of your agents, diffs, code files and the memory of the agents. Folder paths and the keys and passwords that Clubmate knows are cut out of the texts. Clubmate cannot find every secret.
- **Who can read it:** the people you invite, the AI agents that they use on their own Macs, and whoever runs the server. We do not run it and receive nothing from it.
- **When you stop:** you can take the board back. The server then deletes its copy, but its backups and what people have read stay. If the server does not answer, you can take the board back without it, and the copy on the server stays.

## Changes

We change this page in this file. The date at the top shows the last change. New data is never sent under a consent that you gave for something else.

## Contact

Open an issue at https://github.com/ggfarmco/clubmate/issues.
