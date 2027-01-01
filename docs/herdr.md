# herdr agents

[Documentation index](README.md)

Flux for Android and Flux for macOS show the coding agents that [herdr](https://herdr.dev) runs on your Omarchy computer.
You can see the status of each agent, read its recent output in color, and get a notification when an agent needs input or finishes.
On Android, a [home screen widget](#home-screen-widget) shows the agents that need you.
When you turn on **Agent control**, you can also answer an agent with taps, send it text, start new agents, and close agents.
You can answer a blocked agent from its notification in Flux for Android, Flux for iOS, Flux for Windows, and Flux for macOS. See [Answer from the notification](#answer-from-the-notification).
When you also turn on terminals, Flux for Android opens herdr terminals and types commands in them.
With control on, Flux for Android can also show the live terminal of an agent, and you can scroll and tap in it.

The phone uses the Flux link that it already has.
It needs no new port, no firewall rule, and no new pairing.
This page describes the phone. A Mac works the same way, and [Use a Mac](#use-a-mac) describes where it differs.
An iPhone with [Flux for iOS](ios.md) works like the Android phone. It dictates in the languages of the iPhone, and it gets agent notifications only while Flux runs.
Flux for iOS and Flux for macOS do not show the live terminal.

```text
herdr server ── Unix socket ── fluxd ── Flux TLS link ── Flux for Android
```

`fluxd` is the only herdr client.
The phone never connects to the herdr socket.

## Requirements

- herdr with API protocol 22 or newer. herdr 0.9.1 uses protocol 22.
- herdr and `fluxd` run as the same desktop user. `fluxd` refuses a herdr socket that belongs to another user.
- A `fluxd` and a Flux for Android or Flux for macOS that both include this feature.
- For answers, new agents, and the [live terminal on Android](#live-terminal-on-android): **Agent control** on. See [Answer an agent](#answer-an-agent).
- For the [live terminal on Android](#live-terminal-on-android): herdr 0.9.3 or newer, `herdr_control = true`, and a screen lock on the phone. The herdr server and the `herdr` CLI in the `PATH` of `fluxd.service` both need herdr 0.9.3 or newer.

To check the desktop side, run:

```sh
flux-cli doctor
```

When herdr runs and `herdr_control = true`, `flux-cli doctor` prints these lines:

```text
✓ herdr 0.9.3 runs, so the phone can show its agents
✓ herdr 0.9.3 runs, and fluxd runs /usr/bin/herdr 0.9.3, so the phone can show the live terminal
```

With herdr 0.9.1 or 0.9.2, the phone shows the agents, and the second line names the problem and the fix.

When herdr-core is installed, `flux-cli doctor` also prints a line for the Herdr app.
See [Use the herdr app](#use-the-herdr-app).

The live terminal is optional.
With `herdr_control = false`, the second line is a note and not a problem:

```text
- The live terminal on the phone needs herdr_control = true in config.toml
```

## See your agents

Each app shows the output of an agent as a thread.
Each app also shows the Git changes of the agent.
See [Agent diff review](workflows.md#agent-diff-review).

1. Start herdr on the computer.
2. Open Flux for Android or Flux for iOS. Each agent has a chat in **Chats**. An agent that waits for input is on top, under **Needs you**.
3. Select an agent to open its chat.

When you name a herdr tab, the title of its agent or terminal starts with the name, for example `Dev1 · Claude Code`.
So 2 agents with the same title show apart. A tab that herdr names by its number adds nothing.

On Android, agents show in 2 places only: **Chats** and the **Agents** widget.
**Remote** shows no agent list.
When a computer has 2 or more herdr sessions, the **Agents** section of **Chats** shows a session strip.
See [Use herdr sessions](#use-herdr-sessions).
To see the herdr terminals of 1 computer, open the menu of its chat and select **Terminals**. The entry shows when the computer allows terminals.

The agent screen of Flux for Android and Flux for iOS has these parts:

- The top bar shows the agent with a dot for its status, the task, and the agent, the project, and the computer. The **Changes** key opens the changes. The menu has **Refresh**, **Show keys**, and **Close the agent**.
- A thin bar moves under the top bar while the agent works.
- The thread shows the messages of the agent, its tool calls, the files that it changed, and your prompts. Select a tool call to show its result. On Android, the thread of Claude Code, OpenCode, and agy comes from the session log of the agent. See [The thread from the session log](#the-thread-from-the-session-log). For another agent, Flux reads the lines on its screen. Lines that it cannot read show as terminal lines.
- The dock at the bottom shows the question and the choices of a blocked agent, the step of a working agent with **Interrupt**, or the end of a finished turn. The text field and the mic key are under it.
- When **Agent control** is off on the computer, the dock of Flux for Android says so and names the Access card in Flux on the computer. See [Answer an agent](#answer-an-agent).

On Android, **Needs you** puts requests from reachable computers first. The agent card shows the command or other context that Flux reads above the choices.
The thread formats Markdown headings, bold text, fenced code, and tables with vertical bars and a header rule.
To copy one code block, tap its copy key. To copy the recent terminal text, select **Copy output** in the menu.
In a narrow chat, the menu also holds **Changes** when **Live** takes its place.

Each app also reads these parts of the agent screens:

- Claude Code 2.1 sums up tool calls in 1 line, for example `Read 2 files, ran 3 shell commands`. The thread shows each summary as a tool call. A shell command that runs shows its description, and its result shows the command.
- A table that the agent draws with box characters shows as a grid of cells. A wide table scrolls to the side.
- The result of an edit shows the added lines in green and the removed lines in red. A diff that opencode shows in 2 columns shows in 1 column.
- The task list of opencode shows as **Todos** with the count of done tasks. A file that opencode creates or deletes counts in the changed files.
- When the read starts inside a long block, the start of the thread shows that block as **Earlier output**. Select it to show its lines.

### The thread from the session log

Claude Code, OpenCode, and agy keep a log of each session on the computer.
`fluxd` reads the end of this log, and Flux for Android shows it as the thread.
The log has the whole text of each message, and the screen has only the lines that fit.
So the thread shows no banner, no input line, and no line that the screen cuts.

- A message shows its headings, lists, tables, code, and links. A tap on a web link opens it.
- A prompt shows the names of its photos and files. A prompt with more than 12 lines folds. To see all of it, select **Show all**.
- 2 or more finished tool calls in a row show as 1 line, for example `Ran 3 commands, read 2 files`. Select the line to show the calls. Select a call to show its result.
- A tool call that runs shows a ring. The files that the agent edits show with their added and removed lines.
- The last plan of the agent shows its steps, with a mark for each finished step.
- An interrupt, a summary of the conversation, and an error show at their place in the thread.
- The thread starts with the last 120 items. To load 120 more, up to 600, select **Show older messages** at its start.

The question of a blocked agent and its choices still come from the screen.
The dock of a working agent shows the step of its plan or the command that runs.
The choices also show for a menu without numbers, for example the quota menu of agy.

The thread needs the session ID that the herdr integration of the agent reports.
To read an OpenCode session, `fluxd` runs the `sqlite3` command, which opens the database of OpenCode read-only.
Without the session ID, the log, or the command, the thread shows the lines of the screen, as in earlier versions.
Codex and the agents of the herdr app also show the lines of the screen.
Flux for iPhone, Mac, and Windows does not read the session log.

Flux for macOS opens the chat of an agent in the detail column of its window, next to the list of chats. The window toolbar shows the agent with a dot for its status, the task, the agent, the project, and the computer. It also has **Changes**, **Keys**, the copy button, and the refresh button. See [Use a Mac](#use-a-mac).

The list puts blocked agents first, then done, working, idle, and unknown agents.
A blocked agent waits for an approval or for the answer to a question.
Idle and done agents are ready for new input.

### The link note

When Flux for Android shows an agent thread, a note above the dock tells the state of the link to the computer:

- While the computer is connected and the phone has output, a line above the thread shows `Output from HH:MM` and the age of the output, for example `now` or `3m`.
- While the phone connects to the computer, a card above the dock shows `Connecting to COMPUTER`.
- When the computer is not reachable, the card shows `COMPUTER is not reachable.` and `This output is from HH:MM.` The choices take no tap. The card has a **Retry** key.

When the computer comes back, the card goes away and the output updates with no tap.
The phone detects a lost computer within 90 seconds.

In **Chats** and in the **Agents** widget, each row of a computer that is not reachable shows `Not reachable since HH:MM`.
The row is dim, and its waiting time and working time stop.

On Android, the **Live** key in the top bar shows the live terminal of the agent in the place of the thread.
See [Live terminal on Android](#live-terminal-on-android).

The output screen of the phone shows up to 1000 lines of recent output.
The screen part of the output has the colors and styles of the terminal.
The older lines above it are plain text.
It reads the output again every 5 seconds while the agent works, and after each status change.
A timed read waits while the last read still loads, so the reads do not pile up on a slow link.
A new status reads at once.
Select refresh to read it at once.

The screen opens at the newest lines.
When you scroll up to read older lines, the screen stays there when new output comes.
To go back to the newest lines, select the arrow at the bottom of the output. On Android, the arrow is a round key at the bottom right of the thread.

Many agents, such as Claude Code, draw in the alternate screen of the terminal.
herdr gets the older lines of such an agent only while the agent is idle, and only as plain text.
While the agent works, the phone shows the older lines from the last idle read above the current screen.
When the two parts do not meet, a dim line says that more lines show when the agent stops.
The phone reads all lines again when the agent stops.
herdr keeps only the recent part of the terminal for some agents, so the screen can show fewer lines.

While a phone controls the agent in Live, `fluxd` does not read the older lines, because herdr scrolls the terminal to read them.
Each device then shows the older lines of the last read above the current screen.
When the two parts do not meet, a dim line says that older lines update when the phone releases this agent.
When `fluxd` has no older lines of the agent yet, the dim line shows above the current screen.
The screen part then has the size of the phone grid.

The phone fits the output to its narrow screen.
Claude Code, Codex, opencode, and other agents draw for the full width of the terminal, so a line from the computer is often wider than the screen:

- The phone joins the rows that the agent wrapped at the width of the terminal, and it wraps the text again at the width of the screen. Without this step, each wrapped row leaves a short piece on the screen. A list item, a rule, and a row of a box stay on their own lines. The phone finds the width of the terminal from a rule or from a row with a background, so it joins no rows in output that has neither.
- A long line wraps, and its wrapped rows start under its text, after the panel bar or the list marker. A list marker is a symbol and a blank at the start of the line, for example `●`, `❯`, `›`, `⎿`, or `-`.
- A rule fills the width of the screen. A rule with a title, for example the session name above the prompt of Claude Code, keeps the title and gets shorter.
- A hint at the right edge of the terminal, for example `new task? /clear to save 120k tokens` of Claude Code, moves to the right edge of the screen.
- A box that is wider than the screen loses its right side, so its rows wrap under the left side. A table keeps all its sides.
- The phone removes the margin that all lines share, extra empty rows, scroll bars, and the half-block edges of boxes.
- A panel, for example a message, a tool call, or a diff line in opencode, fills the width of the screen.
- `fluxd` removes the sidebar that opencode shows in a wide terminal, because its rows share the lines of the conversation. It reads each row of opencode apart, so that herdr does not join a row of the conversation with a row of the sidebar. The status line at the bottom still shows the tokens and the cost.
- The phone also removes the expanded vertical session tabs of OpenCode V2 when their
  titles and **New session** row are visible. This keeps the conversation and
  prompt at the left without changing the tab layout on the computer. Horizontal tabs
  stay in the output. A compact or partially visible vertical rail is not detected yet.
- A centered drawing, for example the opencode logo, moves to the left when that makes it fit.
- When the agent colors suit a dark background and the phone uses the light theme, the phone inverts the lightness of these colors, so the text stays readable. It does the same for colors that suit a light background in the dark theme.
- Many phone fonts do not have the symbols `⏵`, `⏴`, `⏶`, `⏷`, and `⏺`. The phone shows `▸`, `◂`, `▴`, `▾`, and `●` in their place. Flux for Android also draws the rule characters `─`, `━`, and `═` itself, because its mono font has no glyphs for them.

A wide terminal makes OpenCode show a diff in 2 columns, for example in a permission dialog.
The 2 columns do not fit the screen of a phone.
To show each diff in 1 column in OpenCode V2, set `diffs.view` to `unified` in `~/.config/opencode/cli.json` on the computer:

```json
{
  "$schema": "https://opencode.ai/v2/cli.json",
  "diffs": {
    "view": "unified"
  }
}
```

### Live terminal on Android

Flux for Android can show the live terminal of an agent in the place of the thread.
The phone then controls the pane on the computer.
The thread stays the default on Android.
Flux for iOS and Flux for macOS show the thread and do not have Live.

Live needs these items:

- herdr 0.9.3 or newer for the herdr server.
- herdr 0.9.3 or newer for the `herdr` CLI in the `PATH` of `fluxd.service`. `fluxd` runs this CLI for each live terminal.
- For an agent of the herdr app: herdr-core with `terminal.attach`. `fluxd` attaches to the terminal through the socket of herdr-core.
- `herdr_control = true`. See [Answer an agent](#answer-an-agent).
- A `fluxd` and a Flux for Android that include Live.
- A screen lock on the phone.

The **Live** key shows in the top bar of an agent screen when the computer is online, the agent runs, and the computer offers control.
With an older `fluxd`, an older herdr, or `herdr_control = false`, the key does not show, and the agent screen shows the output as before.
To find the cause, run `flux-cli doctor` on the computer.
It checks `herdr_control`, the herdr server, and the herdr CLI of `fluxd`. See [Requirements](#requirements) for its herdr lines.

To show the live terminal:

1. Open the screen of an agent.
2. Select **Live** in the top bar.
3. Unlock the phone with the fingerprint or the screen lock in the **Open the terminal** prompt.

A valid unlock from the last 5 minutes opens Live with no prompt.
The replies to agents use the same unlock.

The live terminal then takes the place of the thread.
With a computer that supports live input, a key row takes the place of the dock.
A line above it tells that the keys go straight to the pane.
The key row has the digits of the choices of a blocked agent, Esc, Tab, Up, Down, Enter, and a keyboard key.
On a narrow screen, swipe the row sideways to reach more keys. The keyboard key stays in place.
The keyboard key shows the phone keyboard.
A tap on the terminal does not open the keyboard.
The keyboard types directly into the agent, and Return sends Enter.
To dictate, use the mic of the phone keyboard.
Text from the keyboard with a line break or a tab, or of 256 characters or more, goes to the agent as one bracketed paste.
The line breaks of a paste stay in the paste and do not submit the prompt.
The agent applies its own paste handling.
A shorter block, for example a swiped word, goes as typed text.
An image that you paste with the keyboard goes to the clipboard of the computer, and then Ctrl+V lets the agent attach it.
The phone turns the image upright and sends it as a PNG of at most 2048 pixels on its long side.
Input waits for the first frame and the unlock.
A reconnect does not send old input again.
Live starts with the keyboard hidden.
When the phone loses control, the keyboard hides, and a reconnect does not show it again.
The thread without Live keeps the dock with the text field, **Send**, and the mic key.
An older computer keeps the dock under the terminal in Live too.
The text field keeps its draft while Live shows.
When Live ends after you typed text with no Enter after it, a note above the text field tells you that the input of the agent can still hold that text.
**Send** then adds the new text after it.
**Refresh** does not show in the menu while Live is on.
The phone then reads the output when Live opens, when the status changes, and after a tap on a choice, so the digits of the choices stay current.
After a tap on a choice, the choices take no tap until the next output arrives.
Until the first full screen draws, a cover shows **Opening the terminal…**.
The cover shows **Reconnecting…** while Live opens the stream again.
The terminal uses the colors of the computer theme for the default colors, and it keeps the colors that the agent sets.

Live changes the pane on the computer:

- herdr resizes the pane to the grid of the phone, about 60 columns. The agent draws its screen for that grid.
- When the width of the view changes, for example after a rotation, the phone resizes the pane again and keeps control.
- While the keyboard shows, the pane keeps its size, and the view shows the bottom rows.
- When the phone releases control, herdr gives the pane the size of the desktop again when the desktop has an attached herdr client. Without such a client, the next herdr client that attaches sets the size.
- One device controls a pane at a time. Another device cannot take control until the first device releases it.

The gestures on the live terminal are:

- One finger scrolls the agent on the computer. After a quick swipe, the scroll continues for a short time. A new touch stops it.
- A short tap clicks the left mouse button at the cell under the finger, for example on a button of the agent. herdr sends the click only to an agent that uses the mouse. A drag, a long press, and a touch that stops a scroll do not click.
- Two fingers zoom and pan the view on the phone. They send nothing to the computer.

Typing in Live goes to the agent at once.
A digit or Return can answer a dialog of the agent, for example an approval.
The text field refuses a prompt while the agent waits for a choice, but Live has no such guard.
When the keyboard replaces a word, for example with a correction or a completion, Live sends backspaces and the new word at once.
A correction reaches only the text that you typed after the last key of the key row, Return, a tap, a choice, or an image.
After such a key, the agent can change its line, so the keyboard starts again with an empty line.
A hardware keyboard types too.
It sends Enter, Tab, Shift+Tab, Esc, Backspace, Delete, Home, End, Page Up, Page Down, F2, Shift+F2, and the arrows as keys.
It also sends safe Ctrl chords such as Ctrl+T for effort, Ctrl+P for the command palette, and Ctrl+X for the OpenCode leader key.
AltGr types its characters, for example `@` and `{`.
Ctrl+C, Ctrl+D, and Ctrl+Z stay blocked on agent panes so a hardware keyboard cannot end or suspend the agent.

Live releases control when you select **Live** again, select **Changes** in the menu, leave the agent screen, or put the app in the background.
When the app comes back while the unlock is valid, Live takes control again.
The unlock stays valid for 5 minutes, and Live does not extend it.
When the unlock ends, Live ends, also while the terminal shows.
While the computer is not reachable, the agent screen says so, and the **Live** key stays on.
When the computer connects again while the unlock is valid, Live opens again.
When the link drops during the unlock prompt, the prompt shows again after the computer connects again.

Live also ends by itself in these cases:

- You cancel the unlock, or the phone has no screen lock.
- The agent ends, or herdr closes the pane. The phone ends Live when the agent list of the computer no longer has the agent. A new agent in the same pane does not open Live. To open it, select **Live** again.
- `fluxd` stops the stream, for example after a change of `herdr_control` or when herdr stops.
- The computer refuses the open. The line at the top of the thread shows the error of `fluxd`. When `fluxd` marks the error as temporary, Live first tries again, as for a failed stream.
- The stream fails, or the computer does not answer. Live first tries again 4 times, after 1, 2, 4, and 8 seconds. After a stream shows for 30 seconds, the count of tries starts again.
- Android stops the page that draws the terminal, for example to free memory.

When Live ends by itself, a line at the top of the thread tells why, for example `The unlock ended. Tap Live to open the terminal again.`
When the agent ends or herdr closes the pane, the line shows above **The agent is gone**.
Without `herdr_terminals`, the phone does not get the list of panes, so the line for a closed pane also says that the agent ended.
TalkBack reads this line.
The next tap on **Live** removes it.

If TalkBack is on when Live opens, TalkBack can read the rows of the terminal.
TalkBack does not read each new frame aloud.
To read or copy the text of the agent, end Live and use the thread.

Live shows the cells of the terminal with their colors and styles.
It does not show images that a program draws in the terminal.
Only an agent screen has Live. The screen of a terminal does not have it.

## Usage

The phone can show the same AI agent usage and limits as the **Agents** module in the Omarchy bar.
`fluxd` reads the records of the module, so the phone needs no account and makes no network call.

On Android, **Chats** shows an **AI usage** row for each computer that can send the records.
The row opens a screen with the limits of each provider, the time until each limit resets, the tokens of today, of the last 7 days, and of all time, and the models that used the most tokens.
The menu of an agent chat also has **Usage**, which shows the record of that agent's provider.

The records are in `$XDG_STATE_HOME/omarchy/agents/usage/<id>.json`, or in `~/.local/state/omarchy/agents/usage/`.
Each file is one provider, with these fields:

- `name`, `tierLabel`, `usageStatusText`, and `authHelpText` name the provider, its plan, its status, and the help of the module.
- `limits` lists each limit with `label`, `percent`, and `resetsAt`. `percent` is a fraction from 0 to 1.
- `todayPrompts`, `todaySessions`, and `todayTotalTokens` count today.
- `recentDays` has the tokens of each of the last 7 days.
- `totalPrompts`, `totalSessions`, and `activeDays` count all time.
- `modelUsage` has the tokens of each model.

The phone gets the sum of `recentDays` as the tokens of the week.
It gets the sum of `modelUsage` as the tokens of all time, and the 5 models that used the most tokens.
The names of the models are the raw ids of the records.

A limit with no `title` gets the title that the module derives from its label, for example **Session**, **Weekly**, or **Monthly**.

`fluxd` hides a provider whose `enabled` is `false` under `providers` of the `omarchy.agents` object in `$XDG_CONFIG_HOME/omarchy/shell.json`.
The providers follow `$XDG_STATE_HOME/omarchy/agents/order.json`, and the rest follow in name order.
A provider with no usage, no limits, and no plan does not go to the phone.

The records can hold the name of an account.
`fluxd` does not send it, and the phone gets only the fields above.

## Notifications

The phone posts a notification when an agent changes to blocked.
It also posts a notification when an agent changes from working to done or idle.
A tap opens the output of that agent.

The phone does not post notifications for the first agent list after it connects.
It waits 2 seconds before a finished notification, because the status can change between tool calls.
When the agent works again, the phone removes its notification.

A notification names the agent, the project, and the computer.
A tap on a notification opens the thread of the agent.
A notification of a finished agent has no action.

To turn off a notification type, use the **Agent needs input** or **Agent finished** switch in **Settings > Alerts on this phone** on the phone.
The switches apply to all computers.
Android also lists the two types as the **Agents that need input** and **Agents that finish** channels.

### Answer from the notification

Each app answers from a notification, with these limits:

| App | Limits |
| --- | --- |
| Android | The unlock of Android is the check. See below. |
| iOS | Only while Flux runs. Each action asks for Face ID, Touch ID, or the passcode, and it opens Flux. See [Flux for iOS](ios.md#agent-notifications-and-the-link-state). |
| Windows | Only while Flux runs. Each button asks for Windows Hello. A dialog with choices has no text path. See [Answer from a notification](windows.md#answer-from-a-notification). |
| macOS | Only while Flux runs. Each action asks for Touch ID or the Mac password. See [Flux for macOS](macos.md#agent-notifications-and-the-link-state). |

The rest of this section describes Android.
With **Agent control** on, Flux for Android adds actions to the notification of a blocked agent.
The notification shows the question line.
To answer, tap an action:

- A question with 2 or 3 numbered choices gets 1 action for each choice. A tap sends the number of the choice. A long label is cut at 24 characters.
- A question with 4 numbered choices or more has no action. A tap on the notification opens the thread.
- A question with no numbered choices gets a **Reply** action. A tap opens a text field in the notification. The text goes to the input of the agent, as **Send** in the dock does.

Android 12 and later asks for the unlock of the phone before Flux sends.
Flux sends nothing until the unlock succeeds.
When the phone is still locked after the action starts, Flux asks Android to dismiss the lock screen and sends only after the dismiss succeeds.
When you cancel the dismiss or it fails, Flux sends nothing and opens the thread.
On Android 10 and 11, each action opens the thread after the unlock and sends nothing by itself.

Before Flux sends, it reads the agent again.
When the question changed since the notification, Flux sends nothing. This holds for a choice and for **Reply**.
It opens the thread with the current choices and the line `The question changed. Pick again.`
When the link is closed or the read takes more than 3 seconds, Flux also sends nothing and opens the thread.
After a sent answer, Flux removes the notification.

When **Agent control** is off on the computer, the notification has no action.
Its text ends with `Read only`.
See [Access and privacy](#access-and-privacy) for who can answer from a notification.

## Home screen widget

Flux for Android has an **Agents** widget for the home screen.
It shows what needs you on all paired computers, so you see it without opening Flux.

To add the widget:

1. Touch and hold an empty part of the home screen.
2. Select **Widgets**.
3. Find **Flux**.
4. Touch and hold **Agents**, then drag it to the home screen.

The widget shows the same items as **Chats**, in the same order:

1. A fingerprint approval that waits and a pair request. These rows have a 2 dp red border.
2. The agents that wait for input, the newest first. These rows have a 1 dp red border.
3. The agents that work, then the agents that are done, then the idle agents.

Each row shows a dot, the task of the agent, the state word, the agent and the project, and the computer.
The dot is red for an agent that needs input, green for an agent that is done, and dim for an idle agent.
An agent that works has a ring in the accent color.
The state word tells the status in words, so the color is never the only sign.

The header shows the Flux mark, **Agents**, the number of items that need you in red, and the number of computers online.

- Select an agent to open its chat. The widget opens the same screen as the notification of the agent. Back goes to **Chats**.
- Select an approval to open the approval screen. The screen asks for the fingerprint before it signs.
- Select a pair request, the header, or the line under the rows to open **Chats**.

The widget is 4 by 2 cells when you add it.
To resize it, touch and hold it, then drag its edges.
It shrinks to 2 by 1 cells and grows in both directions:

- At 2 by 1 cells, the widget shows the header and the first row. When the first row does not fit, it shows only the header.
- A larger widget shows more rows. When not all rows fit, a line under the rows tells how many more rows are in **Chats**, for example `3 more in Chats`. When that line has no room, the header shows the number in the place of the computers online, for example `3 more`.
- A widget narrower than 240 dp hides **Agents** in the header, and it shows the computer after the agent and the project.
- A widget narrower than 180 dp, for example at 2 by 1 cells, shows only the state word under the task.
- With a large font size, the rows are higher, so fewer rows fit. The widget also takes the narrow form at a larger width.

When the widget has no rows, it shows a quiet state with no red:

| State | The widget shows |
| --- | --- |
| No computer is connected | `No computer is connected` and the time that Flux last saw the computer. The mark is dim. |
| The computers still connect after a start | `Connecting to COMPUTER` |
| No agent runs on a connected computer | `Nothing needs you` and `No agents run on COMPUTER.` |
| No computer is paired | `No computer is paired` |
| Flux is off | `Flux is off` |

The widget uses the theme of the app.
With the **Computer** theme, it uses the theme that changed most recently, as the scope **All computers** does.
Without a theme from a computer, it follows the light or dark mode of the phone.
The widget uses only the color pairs that the contrast guard checks, so its text reaches 4.5:1 and its dots and borders reach 3:1.
See [Theme](android.md#theme).

The widget updates when the agent list of a computer changes, when a computer connects or disconnects, and when an approval or a pair request comes or goes.
A burst of changes gives 1 update, and the widget updates at most once each second.
The widget has no timer and no periodic update, so it never wakes the phone.
When Android stops Flux, the widget keeps its last state until Flux runs again.
Open Flux to update it.

## Answer an agent

**Agent control** is off by default, because an agent runs commands on the computer.
With **Agent control** on, a paired device can make an agent run any command as your user, also when `herdr_terminals` is `false`.
For example, Claude Code runs a prompt that starts with `!` as a shell command, and a reply can approve each command that an agent asks to run.
The setting applies to every paired device.
Turn it on only when you trust each paired device.
See [Access and privacy](#access-and-privacy).

To let the phone send keys and text to the agents, turn on **Agent control** in Flux on the computer:

1. Open Flux on the computer.
2. In the Flux window, open the **Phone** page and find the **Access** card.
3. Select **Turn on** next to **Agent control**.
4. Read the question. It says that each paired device can then run any command as your user through an agent.
5. Select **Turn on** to confirm. Select **Cancel** to keep **Agent control** off.

The key `herdr_control = true` in `~/.config/flux/config.toml` does the same.
Reload the daemon after you edit the file:

```sh
systemctl --user reload fluxd
```

`fluxd` applies the change with no restart.
Within 5 seconds, the phone shows the choices of a blocked agent and the reply controls.
When **Agent control** is off, the dock of an agent on the phone says so and names the Access card.

The output screen then shows the reply controls:

- When the agent is blocked, the phone shows the numbered choices of the dialog as buttons. A tap sends the number of the choice. opencode shows its choices in 1 row, for example **Allow once**, **Allow always**, and **Reject**. The phone numbers them, and a tap sends the arrow keys that select the choice, then Enter. On Android, the first choice has the accent fill. **Write** shows the text field in the place of the choices, and **Choices** shows the choices again.
- The key bar sends Esc, Tab, Shift+Tab, the 4 arrows, and Enter. For OpenCode, it also sends Ctrl+T to cycle effort, F2 for the next recent model, and Ctrl+P for the command palette. In Live on Android, OpenCode also has a **model** key that sends Ctrl+X then `m` to open the model picker. On Android, select **Keys** in the dock of a blocked agent, or **Show keys** in the menu, to show the key bar. **Interrupt** on a working agent sends Esc.
- For an OpenCode session on Android, a bar above the text field shows the active agent, model, and effort, for example `Build · Gemini 4 Neon · xhigh`. Select that bar, or select **Model & effort** in the menu, to switch the agent, reasoning effort, or model live. Favorites and recent models from OpenCode show first. Each change asks for the phone lock, updates the OpenCode session through `opencode api`, and updates the open TUI on the computer immediately.
- The text field sends a prompt to the agent. The clear key empties the field. The expand key opens a large editor with **Send** for a long prompt.
- When the agent waits for a choice, `fluxd` refuses the text with the message `The agent waits for a choice. Pick a choice first.` A digit or Enter in the text can select a choice of the dialog, for example an approval. Pick a choice with the buttons or the key bar first.
- After this refusal, the message shows **Send as answer** next to it while the field holds the same text. Select it when the agent asks a question that needs free text, for example an answer that is not in the choices. The app sends the same text again with `"answer": true`. `fluxd` checks that the agent still waits, types the text on one line, and presses Enter. The iPhone and the Mac show the same action.

With herdr 0.9.3 or newer, the same setting also turns on the **Live** key of Flux for Android.
See [Live terminal on Android](#live-terminal-on-android).

Before the first reply from the app, the phone asks for its fingerprint or screen lock.
The unlock stays valid for 5 minutes.
A reply from a notification uses the unlock of Android. See [Answer from the notification](#answer-from-the-notification).

`fluxd` accepts these keys for an agent pane: `enter`, `esc`, `tab`, `shift+tab`, `up`, `down`, `left`, `right`, `backspace`, `space`, `home`, `end`, `pageup`, `pagedown`, `delete`, `f2`, `shift+f2`, `0` to `9`, `y`, `n`, and these Ctrl chords: `ctrl+a`, `ctrl+b`, `ctrl+e`, `ctrl+f`, `ctrl+g`, `ctrl+j`, `ctrl+k`, `ctrl+l`, `ctrl+n`, `ctrl+o`, `ctrl+p`, `ctrl+r`, `ctrl+t`, `ctrl+u`, `ctrl+w`, and `ctrl+x`.
It refuses `ctrl+c`, `ctrl+d`, and `ctrl+z`, because those keys can end or suspend the agent.
A prompt can have up to 16 KB of text.
`fluxd` removes control characters from a prompt, except line breaks and tabs.

### Attach photos and files

On Android, a prompt can have up to 10 photos and files.

1. In the chat of the agent, select **+** at the start of the text field.
2. Select **Photos** or **Files**.
3. Select the photos or the files. Each one shows above the text field, and a ring shows its upload.
4. Write the prompt. A prompt with a file needs no text.
5. Select **Send**.

To remove a file, select **×** on it.
A file that did not upload has a red border. Select it to try again.
**Send** waits until each file is on the computer.

| Agent | Image | PDF | Other file |
| --- | --- | --- | --- |
| Claude Code | Attached | Path in the prompt | Path in the prompt |
| Codex | Attached | Path in the prompt | Path in the prompt |
| OpenCode | Attached | Attached | Path in the prompt |
| agy | Attached | Path in the prompt | Path in the prompt |
| Another agent, or an agent in the herdr app | Path in the prompt | Path in the prompt | Path in the prompt |

An attached image shows as `[Image #1]` or a similar mark in the prompt of the agent.
For a path in the prompt, the agent reads the file with its own tools.
The paste is not tested with Codex yet.

The phone makes a photo at most 2048 pixels long and removes the place and the other data of the camera from it.
It sends each other file as it is, up to 64 MB.
The computer keeps the files in `~/.local/share/flux/agent-files`. Only your user can read this folder.
`fluxd` deletes a file that is older than 7 days when the next file arrives.
The clipboard of the computer does not change.

The **+** key needs **Agent control** and a `fluxd` that takes files. Flux for iPhone, Mac, and Windows does not have it.

## Start an agent

With **Agent control** on, the phone can start a coding agent on the computer.

1. In Flux for Android, select the **+** key at the top of **Chats**. Or open a computer chat and select **New agent or terminal** in its menu.
2. When more than 1 computer lets the phone start an agent, select the computer.
3. Under **Run**, select the agent, for example `claude` or `codex`.
4. Under **Folder**, select a folder. To find a folder, type or speak a part of its name. To use another folder, type its path, for example `~/Code/app`. The folder must exist on the computer.
5. When the folder has a herdr workspace, select **New tab in** that workspace or **New workspace**. A folder without a workspace opens in a new workspace.
6. Select **Start**.

The folder list shows your home folder and the folder of each herdr workspace, in the order of the herdr sidebar.
Each folder shows the number of agents in its workspace.
The phone keeps the last agent and folder of each computer for the next start.

Before the first start, the phone asks for its fingerprint or screen lock.
When **Agent control** is off on all computers, the **+** key shows a message that names the Access card.
herdr opens a shell in the folder, runs the agent command there, and waits until it finds the agent.
The start can take 30 seconds.
The phone then opens the screen of the new agent.

The list shows only the agents that can run on the computer.
`fluxd` looks for the command of each agent kind in its `PATH`.
A mise shim or an Omarchy launcher counts only when `mise which` finds the tool active in your home folder.
`fluxd` never runs an agent command to check it, because an Omarchy launcher installs its tool on the first run.
`fluxd` checks the agents again each minute, so a new install shows within a minute.
The check runs in the background, so the agent list does not wait for it.
One start from each device runs at a time. A second start from the same device gets an error until the first one ends.
When the agent does not start, `fluxd` closes the new pane and the phone shows the last line of the shell, for example `command not found`.

A new agent in a new folder can ask if you trust the folder.
The agent is then blocked, and the phone shows the choices.

## Close an agent

With **Agent control** on, select **Close** on the screen of an agent, then confirm.
herdr closes the pane, and the agent in it stops.
When the pane is the last one of its tab, herdr also closes the tab.
When the tab is the last one of its workspace, herdr also closes the workspace.

## Use terminals

Terminals let the phone type commands in each herdr pane that has no agent, so they are off by default.
`herdr_control` alone already lets an agent run commands for the phone.
To let the phone open herdr terminals and type in them, set these keys in `~/.config/flux/config.toml`:

```toml
herdr_control = true
herdr_terminals = true
```

Reload the daemon:

```sh
systemctl --user reload fluxd
```

The menu of a computer chat then has **Terminals**, and the **Terminals** screen lists each herdr pane that has no agent.
The list includes the panes that you opened on the computer, for example a `sudo -i` shell or an SSH session.
The phone can read and type in each of them.
Select a terminal to see its output and to type in it:

- Type a command in the field, then select **Run**. The phone types the command and presses Enter.
- The clear key empties the field. The expand key opens a large editor with **Run** for a long command.
- To speak a command, select the mic key next to **Run**. The command goes in at the cursor without the capital and the period of a sentence. Read it, then select **Run**.
- The key bar sends Esc, Tab, Ctrl-C, Ctrl-D, Up, Down, and Enter.
- The screen reads the output again every 3 seconds. A read waits while the last read still loads.
- To close the terminal, select **Close**, then confirm.

To open a new terminal, select **New agent or terminal** in the menu of the computer chat, then select **terminal** under **Run**.
Agents show only in **Chats**, so the **Terminals** screen lists no agent.

Before the first input, the phone asks for its fingerprint or screen lock.
The unlock stays valid for 5 minutes.

`fluxd` accepts these keys for a terminal: `enter`, `esc`, `tab`, `shift+tab`, `up`, `down`, `left`, `right`, `backspace`, `space`, and `ctrl+a` to `ctrl+z`.
A command can have up to 16 KB of text.
`fluxd` removes control characters from a command and changes line breaks and tabs to spaces.

## Dictate a reply

To talk to an agent instead of typing, use the mic key next to **Send**.
The phone changes your speech to text in the reply field.
The audio does not go to the computer.

- To start, tap the mic key. To stop, tap the red stop key in the panel.
- To talk only while you hold the key, press and hold it. The dictation stops when you release it.
- To drop the dictation, select the close button in the panel.

While the phone listens, a panel takes the full width of the reply bar.
It shows the language, the time, a live voice wave, and the words so far.
The final words are bright. The words that the recognizer still hears are dim and can change.
A pause does not end the dictation.
The dictation ends when you stop it, after 20 seconds with no speech, or after 5 minutes.
When the app goes to the background, the dictation ends and keeps its words.

The text goes in at the cursor of the field and stays there.
Read it, then select **Send**.
The send asks for the phone lock, as a typed prompt does.

Flux uses the on-device speech recognizer of Android when the phone has one.
The recognizer tries the phone languages in the order of the Android language settings and uses the first one that it has a model for.
For example, the Google on-device recognizer has no Norwegian model, so a phone with Norwegian and then English uses English.
The panel header shows that language.
The recognizer also gets the agent, project, and workspace names, so that it can spell them.
When the phone has no on-device recognizer, Flux uses the default recognizer and asks it to stay offline.
That recognizer can use a network service when it has no offline model for the phone language.

### Choose or download a language

To use another language, select the language button in the panel header.
The dictation stops, and its words stay in the field.
The language picker opens:

- **Automatic** uses the phone languages in order, as described above.
- **On this phone** lists the languages that have a model. Select one to use it. The next dictation starts at once.
- **Download** lists the languages that the recognizer can download. Select one to download it.

Android asks you to confirm each download and shows its size.
The picker shows the progress, and it selects the language when the download is done.
Android downloads each model from Google once.
Dictation then runs on the phone, and the audio stays on the phone.
Flux keeps the language that you select for the next dictations.

Android 13 and later can list and download models.
Android 14 and later also report the progress of a download.
On Android 12 and earlier, the picker lists only the phone languages.

The first dictation asks for the microphone permission.
The mic key does not show when the phone has no speech recognizer.

## Use a Mac

Flux for macOS shows the same agents and sends the same replies as the phone.
It shows up to 1000 lines of output.
It starts agents, but it does not close them, open terminals, or show the live terminal.

- Each agent has a chat in **Chats** in the sidebar of the window. An agent that waits for input is on top, under **Needs you**. See [Chats and navigation](macos.md#chats-and-navigation).
- A click on an agent opens its chat in the detail column. The chat shows the thread and the dock, as the agent screen of the phone does. The toolbar shows the agent with a dot for its status, the task, the agent, the project, and the computer.
- **Control** shows the agents of the computers in scope. A click on an agent opens its chat.
- **Agents Window** in **Control** opens a window with the agent list on the left and the thread of the selected agent on the right. When more than 1 computer has agents, Flux asks which one. The **Agents…** item of a computer in the menu bar panel and **Open Agents…** on the page of a computer open the same window.
- To start an agent, select the **+** key at the top of **Chats**, **Start Agent** in **Control**, **Agent** in the tray of a computer chat, or **Start an Agent…** in the menu of a computer chat. The sheet works as [Start an agent](#start-an-agent) describes, with agents only, and asks for Touch ID or the Mac password before the start. The chat of the new agent then opens. A line above the reply field shows the state of the first task.
- The agents window also starts agents, with the add button under the agent list, or **Start an agent** when the computer has no agents yet. The window then selects the new agent.
- **Browse…** next to the folder search shows the folders of the computer, and opens at the chosen folder. It uses [Get files](features.md#browse-pc), so it shows the same folders, without hidden ones, and the computer shows that Get files is open. The picker and the Get files window share 1 session, so a folder that opens in one also opens in the other.
- The menu bar panel shows the agents that need you as cards with their choices. **Open chat** on a card opens the chat of the agent in the window.
- The output uses the colors of Tokyo Night in dark mode and Tokyo Night Day in light mode.
- The Mac fits the output to the width of the window, as the phone does. See [See your agents](#see-your-agents).
- When you scroll up to read older lines, the output stays there when new output comes. To go back to the newest lines, select the arrow at the bottom of the output. On Android, the arrow is a round key at the bottom right of the thread.
- Each message and each output line selects its own text. To copy all the output, select the copy button in the toolbar of the chat or above the thread in the agents window.
- Press Command-R to read the output again. Press Command-D to show the changes.
- Return sends the text. Shift-Return adds a line break.
- Before the first reply, the Mac asks for Touch ID or the Mac password. The unlock stays valid for 5 minutes, until the Mac sleeps or locks.
- The **Agent needs input** and **Agent finished** switches are in **Settings > Features**. They apply to all computers. A click on a notification opens the agent in the agents window, also while the main window is closed.

### Dictate on a Mac

The mic key works as on the phone: click to start and stop, press and hold to talk, and select the close button to drop the dictation.
The dictation ends when you stop it, after 20 seconds with no speech, or after 5 minutes.
It does not end when Flux goes to the background.

The Mac uses the Speech framework of macOS.
When the Mac has the speech model of a language, the recognizer runs on the Mac and the audio stays on the Mac.
For other languages, Apple transcribes the speech, so the audio goes to Apple.
The language button in the panel shows a laptop for a language on the Mac and a cloud for a language that Apple transcribes.
The audio never goes to the computer.

- **Automatic** tries the languages in **System Settings > General > Language & Region** in order. It uses the first one that has a speech model on the Mac. When none has a model, it uses the first one that Apple transcribes.
- A Mac language often has the region of the Mac, for example English (Norway). Flux then uses another region of the same language. It prefers the language that the speech recognizer of macOS uses by default.
- To choose a language, select the language button in the panel. The picker lists **On this Mac** and **Transcribed by Apple**. Flux keeps the language for the next dictations.

macOS downloads the speech models itself, so the picker has no download list.
To get the model of a language, add the language under **Dictation** in **System Settings > Keyboard**, then open the picker again.

The first dictation asks for Speech Recognition and the microphone.
The mic key does not show when the Mac has no speech recognizer.

## Turn the feature off

To stop sending agents to the phone, set this key in `~/.config/flux/config.toml`:

```toml
herdr = false
```

Reload the daemon:

```sh
systemctl --user reload fluxd
```

The phone then shows that the feature is off on the computer.

## Use herdr sessions

`fluxd` follows the default herdr session and each named session at the same time.
A named session is a session that you start with `herdr session attach NAME`.
When a computer has more than one session, the **Agents** section of **Chats** shows a session strip on Android, and the agent list shows a session picker in the other apps.
Pick a session to see its agents and to start agents in it.
The app keeps the choice for each computer.
Each session shows the number of its agents that wait for you.
Notifications come from the agents of all sessions.

`fluxd` finds the default session at the first path that applies:

1. `$HERDR_SOCKET_PATH`
2. `$XDG_CONFIG_HOME/herdr/herdr.sock`
3. `~/.config/herdr/herdr.sock`

It finds the named sessions in `$XDG_CONFIG_HOME/herdr/sessions/`, or in `~/.config/herdr/sessions/`.
Each folder there with a `herdr.sock` socket is a session.
`fluxd` looks for new and removed sessions every 10 seconds, and when the app opens the agent list.
The app lists only the named sessions that run.

To list the sessions, run:

```sh
herdr session list --json
```

When `HERDR_SOCKET_PATH` names the socket of a named session, `fluxd` follows that session as the default session and does not list it again.

An app without session support and an older `fluxd` keep working together with the new versions.
An older app shows the default session only.
An app with session support shows no picker when the computer has an older `fluxd`.

The live terminal works in each session.
`fluxd` checks the herdr version of the live terminal with the default session, so the default session must run.

## Use the herdr app

The herdr app runs its agents in herdr-core, not in the herdr server, so the app and the terminal app do not share agents.
`fluxd` follows herdr-core as one more session, named `herdr-app`, next to the herdr sessions.
Pick `herdr-app` in the session picker to see the agents and terminals of the app.
The agents of the machines that the app added, such as a server over SSH, are there too, with the machine name before the space.

A terminal is an agent when its program reports its status to herdr-core, as Claude Code, Codex, and opencode do.
The other terminals are terminals.

In the herdr app, you can read an agent, answer it with text and keys, get its notifications, review its changes, and close it.
Flux cannot start agents or open terminals in the app yet.
On Android, the **Live** key of an agent also shows the live terminal of the herdr app through `terminal.attach`: you can type, press keys, paste, and resize the pane.
The first paint carries the last 2000 lines of history, so a scroll gesture moves the scrollback of the phone.
When the program reports the mouse, a scroll or a tap goes to it as a wheel or a mouse report instead.
The output of an agent in the app has colors with a herdr-core that has the `ansi` option of `terminal.read`.
With an older herdr-core, the output is plain text, and the choices of an opencode permission dialog take Keys instead of buttons.
A terminal of the app takes text only with Enter after it.

`fluxd` finds herdr-core at the first path that applies:

1. `$HC_SOCKET`
2. `$XDG_RUNTIME_DIR/herdr-core/default.sock`
3. `/run/user/UID/herdr-core/default.sock`
4. `~/.local/state/herdr-core/default/default.sock`

`fluxd` checks that the socket belongs to the same user.
`herdr = true` in `config.toml` turns the herdr app on and off with herdr.
`flux-cli doctor` prints a line about herdr-core when it is installed:

```text
✓ herdr-core 0.1.15 runs, so the phone can show the agents of the herdr app
```

A herdr session named `herdr-app` is not followed, because the herdr app uses the name.

## Access and privacy

The phone can read the agent list and the recent output of an agent pane.
It can also read the end of the session log of an agent that runs in a pane: up to 600 prompts, messages, and tool calls with a part of each result.
This can include text that is no longer on the screen of the agent.
`fluxd` finds the log with the session ID from herdr, so a phone cannot ask for another session or for a file.
`fluxd` also lets a paired device watch the live terminal of an agent pane, with no input. Flux for Android does not use this.
With `herdr_control = true`, it can also send the keys in the list above and prompts to an agent, start agents, and close agent panes.
It can also control the live terminal of an agent pane: type, paste text and images, click at any cell, scroll, and resize the pane to its grid.
An image paste replaces the clipboard of the computer, also with `auto_clipboard = false`.
A click can press each button of the agent, for example an approval.
The phone can also send files for a prompt. `fluxd` picks the folder, cleans the file name, and never opens or runs the file.
An agent runs commands, so a reply has the same power as a prompt that you type on the computer.
`herdr_control` alone lets the phone run any command as your user, also when `herdr_terminals` is `false`.
For example, the phone can start Claude Code in any folder and send a prompt that starts with `!`, which Claude Code runs as a shell command.
`fluxd` reads and sends only to panes that hold an agent in the last agent list.
herdr also checks that an agent is in the pane before it sends a key or a prompt.
`fluxd` ends a live terminal when the agent leaves its pane.
`fluxd` finds this in the agent list of herdr, so the stream can run for a short time after the agent ends.

With `herdr_terminals = true` and `herdr_control = true`, the phone can also read, type in, open, and close each herdr pane that has no agent.
These panes include the panes that you opened on the computer, for example a `sudo -i` shell or an SSH session.
The phone can then run any command in them, also as root or on the remote host.
A device needs `herdr_terminals` to watch or control the live terminal of a pane without an agent.
Without this setting, `fluxd` answers the open as for a pane that it does not know.

`herdr_control` and `herdr_terminals` apply to every paired device, for example a second phone, a tablet, or a Mac.
A [device restriction](workflows.md#per-device-access) can turn them off for one device.
The app asks you to unlock it before the first reply and before Live, but `fluxd` cannot check that the app did.
The Access card in Flux on the computer turns **Agent control** on and off for the paired phones, and it asks before it turns the setting on.
Turn the settings on only when you trust each paired device.
Unpair the devices that you do not use.

`fluxd` logs each reply with the device name, the pane, and the keys.
For a prompt and a terminal command, it logs the number of characters, not the text.
For an attached file, it logs the number of bytes, not the name.
It also logs each new agent, new terminal, and closed pane.
For a live terminal, it logs the start, each press of a mouse button with its cell, and the end.
It also logs each Enter with the number of characters typed before it, each Esc, each paste with its number of characters, and each image with its size.
While the agent waits for a choice, it logs each typed text with its number of characters, because a digit can select a choice.
It does not log the typed text, the release of a button, a drag, a move, a scroll, or a resize.
When the input to a live terminal fails, it logs only the first error of the stream.

#### Who can answer from a notification

A person who holds the unlocked phone can answer an agent from its notification with 1 tap.
On Android 12 and later, the unlock of Android is the only check for this answer.
The app does not ask for the fingerprint or screen lock again, and the answer does not start the 5-minute unlock of the app.
In the app, the thread and Live keep their own lock, as in earlier versions.
A locked phone sends nothing before the unlock.
A caller that starts the answer without the unlock of Android meets the lock screen of the phone and sends nothing until you unlock.
To stop answers from notifications, turn off **Agent control** or the **Agent needs input** notifications.

Terminal output can contain secrets.
The output and the live terminal go only to paired devices over the Flux TLS link.
`fluxd` does not write the output or the frames of a live terminal to its log.

The [home screen widget](#home-screen-widget) shows the task of each agent, and an agent can make its task from the conversation.
The widget shows no output.
It does not show on the lock screen, but each person who sees the home screen of the unlocked phone can read the tasks.
When that is a problem, remove the widget.

The usage records of the Omarchy agents module can hold the name of an account.
`fluxd` sends only the counters, the limits, and the model ids, and it keeps the account name on the computer.

## How it works

`fluxd` follows each herdr session with its own connection, as below.
`fluxd` subscribes to herdr events for new agents, closed panes, moved panes, and workspace changes.
It also subscribes to the status of each agent pane, because herdr needs a pane ID for that event.
After each event, `fluxd` reads the session snapshot and sends the agent list when it changed.
It also reads the snapshot every 10 seconds, which finds title changes.

When herdr stops, `fluxd` tries to connect every 5 seconds.
When the phone opens the agent list, `fluxd` tries at once.

`fluxd` limits the work that one device can start:

- One read of each pane runs at a time for each device. A read that comes during the herdr calls of that read gets the same answer. A read that comes while `fluxd` sends the answer gets a new read after it.
- When the agent status changes or a reply goes to the pane during the herdr calls, the answer can be old. The reads that came during the herdr calls then get a new read.
- A read that comes during the herdr calls with another line count or format also gets a new read. That read uses the line count and the format of the newest read.
- A read, a reply, or a close for a pane that `fluxd` does not know gets its error at once.
- Up to 4 keys, prompt, input, and close requests run at a time for each device. A 5th request gets the error `fluxd is busy with earlier replies from this device. Try again.`
- Up to 2 reads of a session log run at a time for each device. `fluxd` reads the log again only after the log changes.
- `fluxd` keeps the plain history of an idle agent for 3 seconds, so a new read in that time does not make herdr scroll the agent again. A new status of the agent, a reply to it, and a new agent in the pane end this time.
- One start of an agent or a terminal runs at a time for each device.
- One open of a live terminal runs at a time for each device. A second open gets the error `fluxd already opens a terminal for this device. Try again.` and `"retry": true`.
- Each device has 1 live terminal at a time, and each pane has 1 controller at a time. Another device that asks for control gets the error `another device controls that terminal`.

A read, a reply, and a start can take seconds.
When you unpair the device during that time, `fluxd` does not send the answer.
When you set `herdr = false` during a read, the answer has an error and no text.
When you set `herdr_terminals = false` during the read of a terminal, the answer has an error and no text.
When you set `herdr_control = false` during a live terminal, `fluxd` ends the stream with the code `stopped`.

### Live terminal bridge

For each live terminal of a phone, `fluxd` runs the `herdr` CLI from the `PATH` of `fluxd.service`:

```sh
herdr terminal session control PANE --cols COLS --rows ROWS
```

A stream that only watches the pane runs `observe` in place of `control`.

`HERDR_SOCKET_PATH` in the environment of the CLI selects the herdr session.
The CLI sends the frames of the terminal on its output, and `fluxd` sends them to the phone.
The phone never connects to herdr.

`fluxd` checks the version of the herdr server and of the CLI each time it connects to a herdr server.
It runs `herdr --version` for this check, with a limit of 3 seconds.
When one of the 2 is older than 0.9.3, or `fluxd` cannot run the CLI, the phone gets no live terminal.
The log of `fluxd` and `flux-cli doctor` tell why.

While the check fails, `fluxd` runs it again about once a minute.
It asks the herdr server for its version again, and then it checks the CLI again.
An update of herdr then turns on the live terminal with no restart of `fluxd`.
The log then says that the live terminal on the phone is on, and the phones get the new state.
`fluxd` keeps a check that passed until it connects to a herdr server again.

`fluxd` reads the `PATH` of `fluxd.service` only when it starts.
After a change of that `PATH`, restart `fluxd`:

```sh
systemctl --user restart fluxd
```

`fluxd` answers each open within 15 seconds.
When the phone releases the terminal, `fluxd` sends `terminal.release` to the CLI and closes its input.
herdr then gives the desktop its size back, as [Live terminal on Android](#live-terminal-on-android) describes.
`fluxd` stops a CLI that does not exit within 5 seconds.
The loss of the link, an unpair, and a change of a setting release the terminal in the same way.
When `fluxd` stops a CLI, herdr can keep the pane at the size of the phone.
The log of `fluxd` then says that the terminal session ended with SIGKILL, with the last error line of the CLI.

After an update, `fluxd.service` does not restart into the new binary while a live terminal runs or opens.
The journal then shows the line `the restart waits for the live terminal`.
To let the restart run, stop Live on the phone.

herdr scrolls the terminal to read the history, so `fluxd` does not read the history of a pane while a phone controls it.
A read then gets the cached history and the current screen, as [See your agents](#see-your-agents) describes.
When the phone releases the pane, the next read gets all lines again.
A device that only watches a pane does not change the terminal, so the history stays current.

### Wire format

The packet type is `flux.herdr`.
Both sides send it.
The `kind` field selects the message.

| Kind | Sender | Body |
| --- | --- | --- |
| `state` | Computer | `enabled`, `running`, `usage`, `control`, `terminals`, `attach`, `bridge`, `review`, `agents`, `panes`, `workspaces`, `kinds`, and `sessions` |
| `output` | Computer | `pane` and `format`, then `text` and `truncated`, or `error` |
| `sent` | Computer | `pane` and `action`. When the reply failed, also `error`, and `code` for some errors. |
| `created` | Computer | `what`, then `pane` or `error` |
| `closed` | Computer | `pane`, and `error` when the close failed |
| `request` | Phone | No other fields. The computer answers with `state`. |
| `usage` | Phone | `request`. The computer answers with `usage`. |
| `usage` | Computer | `request` and `providers`, the AI agent usage of each provider |
| `read` | Phone | `pane`, `lines` from 1 to 1000, and `format`. Zero lines means 200. |
| `keys` | Phone | `pane` and `keys`, 1 to 8 key names. The computer answers with `sent`. |
| `prompt` | Phone | `pane`, `text`, `answer`, and `files`, the IDs of up to 10 attached files. The computer answers with `sent`. |
| `thread` | Phone | `pane`, `rev`, `limit`, and `request`. The computer answers with a `thread` that has `pane`, `rev`, `items`, `more`, and `request`. |
| `attach` | Phone | `pane`, `name`, and `request`, and the file as the payload. The computer answers with `attached`. |
| `attached` | Computer | `pane` and `request`, then `file`, `name`, and `size`, or `error` |
| `input` | Phone | `pane` of a terminal, `text`, and 0 to 8 `keys`. The computer answers with `sent`. |
| `create` | Phone | `what` is `agent` or `terminal`, then `agent`, `cwd`, `workspace`, and the optional `herdr_session`. The computer answers with `created`. |
| `close` | Phone | `pane`. The computer answers with `closed`. |
| `terminal_open` | Phone | `request`, `pane`, and `mode`, `observe` or `control`. `control` can add `cols` and `rows` of the grid, from 1 to 1000. The computer answers with `terminal_opened`. |
| `terminal_opened` | Computer | `request`, `pane`, and `mode`, then `session`, `width`, and `height`, or `error`. A temporary error also has `retry`. |
| `terminal_frame` | Computer | `session`, `seq`, `encoding`, `full`, `width`, `height`, and `bytes` |
| `terminal_scroll` | Phone | `session`, `direction`, and the zero-based `column` and `row` of a cell |
| `terminal_mouse` | Phone | `session`, `action`, `button`, and the zero-based `column` and `row` of a cell |
| `terminal_resize` | Phone | `session`, `cols`, and `rows`, from 1 to 1000 |
| `terminal_release` | Phone | `session` and `request`. The computer answers with `terminal_closed`. |
| `terminal_closed` | Computer | `session`, `code`, and `reason`. After a release, also the `request` of the release. |
| `terminal_input` | Phone | `session`, and `text` or `key`, but not both |
| `terminal_paste` | Phone | `session` and `text`. `fluxd` sends the text as one bracketed paste. |
| `terminal_paste_image` | Phone | `session`, and a PNG image as the payload |
| `terminal_input_error` | Computer | `session`, `code`, and `error`. The error of an image paste also has `image`. |

`agents`, `panes`, and `workspaces` of `state` hold the default session only, so an older app sees the default session as before.
The optional `sessions` list of `state` holds the default session first and then each named session that runs, in name order.
Each session has `name`, `default`, `running`, `agents`, `panes`, and `workspaces`, with the same fields as in `state`.
The default session has the name `default`.
The IDs of panes and workspaces in a named session start with the session name and a slash, for example `omarchy/w5:p1`.
The IDs of the default session have no prefix.
Thus an ID is unique on the computer, and the phone sends it back as it is in `read`, `keys`, `prompt`, `input`, `close`, and `terminal_open`.
`fluxd` sends the request to the session of the ID, with the ID of herdr.
A `create` with a workspace opens the pane in the session of the workspace.
A `create` without a workspace opens a new workspace in the session that `herdr_session` names, or in the default session when the field is empty or `default`.
A phone without `sessions` in `state` talks to an older `fluxd`, and it shows the default session only.

The optional `bridge` list of `state` names the actions of the live terminal: `observe`, `control`, `scroll`, `mouse`, `input`, `paste`, and `image`.
A phone sends `terminal_input` only with `input`, `terminal_paste` only with `paste`, and `terminal_paste_image` only with `image`.
Thus a phone finds an older computer and keeps the text field.
An older app ignores the new kinds.

A `terminal_input` types one event in the control stream of the phone.
`text` goes as it is, on one line, with no Enter after it, and it can have up to 16 KB.
`key` is `enter`, `tab`, `shift+tab`, `esc`, `backspace`, `up`, `down`, `left`, or `right`.
`fluxd` encodes each key, and a text cannot hold a control character, so one event cannot hold an escape sequence.
`fluxd` refuses an empty text, a text with a key, a control or directional character, and an unknown key with the code `invalid_input`.
A bridge failure gets the code `input_failed` and ends the stream, so the phone does not type into a stream that stopped.
A session that is unknown, released, or of another device gets no input and no answer, also for an invalid event.
The events keep their order, so a character, a Tab, and an Enter arrive in the order that the phone sent them.

A `terminal_paste` sends text as one bracketed paste.
`fluxd` puts the text between `ESC [ 200 ~` and `ESC [ 201 ~`.
It keeps the line breaks and the tabs, and it drops each other control character and each directional character.
Thus a paste cannot end its own paste or type a key.
herdr removes the markers for a program that did not turn on bracketed paste.
A paste can have up to 64 KB, because a paste is often a code block.
The clipboard of the computer does not change.

A `terminal_paste_image` pastes an image that the phone keyboard took from its clipboard.
The image is the payload of the packet, so the paste does not need clipboard sync.
The phone sends a PNG of at most 2048 pixels on its long side.
`fluxd` accepts only a PNG of up to 16 MiB, 8192 pixels on each side, and 40 million pixels, and it reads only the header.
It refuses a JPEG or another image type with the code `invalid_input`, so an older phone gets a reason.
`fluxd` pastes an image only into an agent, not into a terminal without an agent.
It puts the PNG on the clipboard of the computer and then sends Ctrl+V to the agent.
opencode, Claude Code, and Codex then read the image as an attachment.
The clipboard of the computer then holds the image, as after a copy.
The phone holds the typed events while it makes the PNG, and it sends them after the image packet.
`fluxd` holds the typed events during the transfer and for 500 ms after Ctrl+V, so that the agent can attach the image.
Thus Enter does not submit the prompt before the image.
When more than 96 events wait, `fluxd` refuses the next ones, and the phone gets one `paste_failed`.
One image paste runs at a time on the computer, for all devices.
A second paste during that time gets the code `paste_failed`.
A failed transfer or clipboard write also gets `paste_failed`, and the stream stays open.

When `fluxd` cannot finish an answer because of an internal error, it sends the answer with an `error`, for example `fluxd could not read the pane`.

A `keys`, `prompt`, `input`, `create`, `close`, `terminal_open`, or `terminal_release` packet can have `request`, a number.
The answer `sent`, `created`, `closed`, `terminal_opened`, or `terminal_closed` has the same `request`, so the phone can match a late answer to its packet.
`terminal_closed` has a `request` only when the phone released the stream.
An answer to a packet without `request` has no `request` field.

The computer sends `state` when the phone connects, after each change, and as the answer to `request`.
Each agent has `pane`, `agent`, `status`, `title`, `project`, and `workspace`:

```json
{"kind":"state","enabled":true,"running":true,"control":false,"agents":[{"pane":"w5:p1","agent":"claude","status":"blocked","title":"Custom skin loading","project":"cliamp","workspace":"cliamp"}]}
```

`status` is `idle`, `working`, `blocked`, `done`, or `unknown`.
`project` is the base name of the agent's working folder.
`control` is `true` when `herdr = true` and `herdr_control = true`.
`terminals` is `true` when `control` is `true` and `herdr_terminals = true`.
`usage` is `true` when `herdr = true`.
A phone without `usage` talks to an older `fluxd`, and it hides the usage screen.

A `usage` answer has a `providers` list:

```json
{"kind":"usage","providers":[{"id":"opencode","name":"OpenCode","tier":"Go","status":"","authHelp":"","scope":"","limits":[{"label":"Rolling (5h)","title":"Session","percent":0.05,"resetsAt":"2026-12-01T13:00:44.000Z"}],"stale":false,"fetchedAt":1796115101058,"updatedAt":"2026-12-01T08:51:41.059459+00:00","today":{"prompts":33,"sessions":5,"tokens":164886139},"week":{"tokens":123},"total":{"prompts":2599,"sessions":265,"activeDays":117,"tokens":123},"days":[{"date":"2026-11-25","tokens":298288532}],"topModels":[{"name":"deepseek-v4.1-flash","tokens":123}]}],"request":21}
```

`week.tokens` is the sum of the tokens of the recent days.
`total.tokens` is the sum of all models of the record, also the ones that are not in `topModels`.
`topModels` has up to 5 models.
`days` has up to the 7 days of the record, in the order of the record.
`percent` of a limit is a fraction from 0 to 1.
`fetchedAt` is the time of the last fetch of the limits in epoch milliseconds.
An empty `providers` list means that the computer has no records.

`panes` lists the terminals, and it is empty when `terminals` is `false`.
Each terminal has `pane`, `title`, `project`, and `workspace`.
`workspaces` lists the workspaces with `id`, `label`, and `cwd`, the folder of the active tab.
A `cwd` in the home folder starts with `~/`.
`kinds` lists the agent kinds that the computer can start. It has only the agents that can run, as [Start an agent](#start-an-agent) describes.
Both lists are empty when `control` is `false`.

A `create` with `"what":"agent"` names the agent kind in `agent`, for example `claude`.
`cwd` is a full path, `~`, or a path that starts with `~/`. An empty `cwd` is the home folder.
An empty `workspace` opens a new workspace. A workspace ID opens a new tab in that workspace.
The computer sends `state` with the new pane before `created`:

```json
{"kind":"create","what":"agent","agent":"claude","cwd":"~/Code/flux","workspace":""}
{"kind":"created","what":"agent","pane":"w7:p1"}
```

A `read` with `"format":"ansi"` gets an `output` with `"format":"ansi"`.
Its `text` keeps the SGR sequences of colors and styles.
`fluxd` removes all other escape sequences.
It changes CRLF to LF and removes the blanks with the default background at the end of each line.
Blanks with a background stay, because they draw the panels of full-screen agents such as opencode.
Without `format`, `text` has no ANSI codes.
For an agent, `fluxd` also reads the plain history and puts the ANSI screen under it, because herdr gets the history of an agent in the alternate screen only as plain text.
`text` has at most 1 MB.
When `fluxd` removes older lines to stay in that limit, `truncated` is `true`.

In both formats, `fluxd` removes the C0 and C1 control characters except line breaks and tabs.
It changes each bidirectional control character to U+FFFD: U+061C, U+200E, U+200F, U+202A to U+202E, and U+2066 to U+2069.
It also changes the line and paragraph separators U+2028 and U+2029.
The apps show text with the Unicode bidirectional algorithm, and a terminal does not.
So such a character can show a command in a different order on the phone than on the computer.

The `title`, `project`, and `workspace` of the agents and the terminals, and the `label` of the workspaces, get the same changes.
A program sets the title of its pane, and an agent can make its title from the conversation.
In these fields, `fluxd` also changes line breaks and tabs to spaces.

A reply and its answer look like this:

```json
{"kind":"keys","pane":"w5:p1","keys":["2"],"request":7}
{"kind":"sent","pane":"w5:p1","action":"keys","request":7}
```

When the agent waits for a choice, the computer refuses a `prompt` with the code `blocked`:

```json
{"kind":"prompt","pane":"w5:p1","text":"No, use git clean"}
{"kind":"sent","pane":"w5:p1","action":"prompt","error":"The agent waits for a choice. Pick a choice first.","code":"blocked"}
```

To answer a question that needs free text, the app sends the prompt with `"answer":true`.
`fluxd` then checks that the agent still waits, changes the line breaks to spaces, types the text, and presses Enter.
An app sends `answer` only after the user selects an action to type an answer.

A file goes to the computer before the prompt that uses it:

```json
{"kind":"thread","pane":"w5:p1","rev":"","limit":120,"request":2}
{"kind":"thread","pane":"w5:p1","rev":"66d6473e0c866c2c-false","more":false,"request":2,"items":[{"kind":"prompt","id":"u1","text":"Run the tests"},{"kind":"tool","id":"t1","name":"Bash","input":"npm test","state":"running"}]}
{"kind":"attach","pane":"w5:p1","name":"IMG 2041.jpg","request":3}
{"kind":"attached","pane":"w5:p1","file":"61358854b7de33d9","name":"IMG-2041.jpg","size":184223,"request":3}
{"kind":"prompt","pane":"w5:p1","text":"Fix this layout","files":["61358854b7de33d9"],"request":4}
```

A phone sends `thread` only for an agent that has `"thread":true` in the `state`.
The `limit` is 120 items without a value, and 600 items at most. An answer has up to 512 KB of items.
When the log still has the `rev` of the request, the answer has `"same":true` and no items.
When `fluxd` cannot read the log, the answer has an `error` and `"code":"none"`, and the phone shows the screen of the agent.
Each item has a `kind`:

| Kind | Fields |
| --- | --- |
| `prompt` | `id`, `text`, and `files` with the names of the attached files |
| `text` | `id` and `text` in Markdown |
| `tool` | `id`, `name`, `input`, `note` with the words of the agent, `result`, and `state`: `running`, `done`, or `failed`. An edit has `path`, `added`, and `removed`. |
| `note` | `id` and `text` of an event. The `state` is `failed` for an error. |

A phone sends `attach` only when `state` has `"attach":true`.
`fluxd` takes up to 64 MB for each file and 4 files of 1 phone at a time.
It gives each file its own folder with a random ID, and it keeps only letters, digits, dots, dashes, and underscores in the name.
The prompt names the ID, so a phone cannot name a path of the computer.
For an image that the agent can attach, `fluxd` pastes the path as 1 bracketed paste and waits up to 4 seconds until the agent shows it.
Then it sends the text with the paths of the other files, and Enter.
A blocked agent gets no paste, and the prompt gets the code `blocked`.
With `answer`, and for an agent in the herdr app, each file goes as its path in the text.

`bridge` in `state` lists the live terminal actions that the device can use:

- An empty list when herdr does not run. The list is also empty when the herdr server or the `herdr` CLI of `fluxd` is older than 0.9.3, or `fluxd` cannot run that CLI.
- `["observe"]` without `herdr_control`.
- `["observe","control","scroll","mouse"]` with `herdr_control`.

Flux for Android shows **Live** only when `control` is `true` and `bridge` has `control`.
An older `fluxd` sends no `bridge`, so a new phone shows no **Live** key.
An older app ignores `bridge` and the `terminal_` kinds, and it reads the output as before.

A `terminal_open` with `"mode":"observe"` watches the pane at its size on the computer.
With `"mode":"control"`, the device controls the pane, and `cols` and `rows` set the grid of the pane.
Without `cols` and `rows`, the pane keeps its size.
`session` in `terminal_opened` names the stream.
Only the device and the link that opened a stream can send events to it or release it.
The computer sends `terminal_opened` before the first frame:

```json
{"kind":"terminal_open","pane":"w5:p1","mode":"control","cols":60,"rows":38,"request":12}
{"kind":"terminal_opened","pane":"w5:p1","mode":"control","session":"ts3","width":60,"height":38,"request":12}
```

When `fluxd` refuses an open, `terminal_opened` has an `error`, for example:

- `fluxd does not know that pane`. A pane that the device cannot see gets the same error.
- `replies are off on this computer`, for `control` without `herdr_control`.
- `another device controls that terminal`.
- `fluxd already streams a terminal to this device`.
- `fluxd already opens a terminal for this device. Try again.`
- `fluxd could not open the terminal in time. Try again.`
- `The live terminal needs herdr 0.9.3 or newer on this computer.`

The 2 errors that end with `Try again.` are temporary, and so is `fluxd already streams a terminal to this device`. Their answer also has `"retry": true`:

```json
{"kind":"terminal_opened","pane":"w5:p1","mode":"control","error":"fluxd already opens a terminal for this device. Try again.","retry":true,"request":13}
```

The phone can send the open again after a short wait, and it does not have to compare the text of the error.
`fluxd already streams a terminal to this device` shows while the release of the last stream of the device is still in progress.
The answer with another error has no `retry` field.

`bytes` in `terminal_frame` has the ANSI bytes of the terminal in standard base64, and `encoding` is `ansi`.
A frame can change only a part of the screen, so the phone applies each frame in the order of `seq`.
A frame with `"full":true` draws the whole screen.
Flux for Android shows the terminal and sends gestures only after the first full frame of the stream draws.
`seq` does not acknowledge a scroll or a click.

The input events need a `control` stream:

- `terminal_scroll` sends one wheel step. `direction` is `up` or `down`. `fluxd` sends 1 line with the source `wheel` to herdr, so a device cannot change a scroll into another key.
- `terminal_mouse` sends one mouse event. `action` is `down`, `up`, `drag`, or `move`. `button` is `left`, `right`, or `middle`. Flux for Android sends a left `down` and a left `up` for a tap.
- `terminal_resize` changes the grid of the pane and keeps the stream.

`column` and `row` are zero-based cells of the grid of the stream.
`fluxd` ignores an event for a session that the device and the link did not open.

`terminal_closed` comes after the last frame of the stream.
`code` tells why the stream ended:

| Code | Meaning |
| --- | --- |
| `released` | The phone released the stream. |
| `bridge` | The herdr CLI ended the stream. |
| `agent_ended` | The agent left the pane. |
| `pane_closed` | The pane closed or moved. |
| `stopped` | `fluxd` stopped the stream, for example because herdr stopped, a setting changed, or the link failed. |

`reason` has the text of the end, and it is never empty.
When `fluxd` stopped a herdr CLI that did not exit, `reason` can be `herdr: the terminal session ended with SIGKILL`.

`flux-cli status --json` includes the same agent state in its `herdr` field.
It also has `cli` with the `path`, the `version`, and the `error` of the version check of the herdr CLI. The phone does not get `cli`.

## Troubleshoot

| Problem | Next step |
| --- | --- |
| A thread shows the banner or the input line of the agent | Flux reads the screen, because it has no session log. Run `herdr agent list` and check that the agent has an `agent_session`. Without it, run `herdr integration install` for the agent and start the agent again. For OpenCode, also check that the `sqlite3` command is installed. |
| The **Terminals** entry is missing in the menu of a computer chat | Set `herdr_control = true` and `herdr_terminals = true`, and update `fluxd` and Flux for Android. The entry shows only when the computer sends `flux.herdr` and allows terminals. |
| An agent shows in the Herdr app and not on the phone | Pick `herdr-app` in the session picker. Then run `flux-cli doctor` and read the herdr-core line. See [Use the herdr app](#use-the-herdr-app). |
| A notification has no action and ends with `Read only` | **Agent control** is off on that computer. Turn it on with the Access card in Flux on the computer. |
| A notification has no choice actions | The question has 4 numbered choices or more, or the notification is for a finished agent. Open the thread to answer. |
| An action of a notification opens the thread and sends nothing | The question changed, the link is closed, or the phone runs Android 10 or 11. Read the thread and pick again. |
| A thread says that the computer is not reachable | See [The link note](#the-link-note). Select **Retry**, or check that the computer is on and on the same network. |
| The home screen widget shows old agents | Android stopped Flux, so the widget keeps its last state. Open Flux. The widget updates when the computer connects. |
| The phone says that herdr is not running | Run `herdr status` and `flux-cli doctor` on the computer. |
| The list is empty | Run `herdr agent list`. herdr must detect the agent in its pane. |
| The phone says that the feature is off | Set `herdr = true` and reload `fluxd`. |
| The phone says that replies are off | Turn on **Agent control** with the Access card, or set `herdr_control = true` and reload `fluxd`. |
| The dock says that **Agent control** is off | Turn on **Agent control** with the Access card in Flux on the computer, or set `herdr_control = true` and reload `fluxd`. |
| **New agent or terminal** is missing in the menu of a computer chat | Turn on **Agent control**. herdr must run. |
| The phone says that terminals are off | Set `herdr_control = true` and `herdr_terminals = true`, then reload `fluxd`. |
| An agent kind is missing from the list | Run the agent once in a terminal, so that mise installs it. Then wait 1 minute. The command must also be in the `PATH` of `fluxd`. Run `systemctl --user show-environment` to see that `PATH`. |
| A new agent says that it did not start | Read the last line in the error. Run the agent command in a terminal on the computer to see the problem. |
| The output shows a dim line about more lines | The agent works, and more lines came than one screen. The phone reads them when the agent stops. |
| The output shows a dim line about the release of the phone | A phone controls the agent in Live. The older lines update when the phone releases the agent. |
| The **Live** key is missing on the agent screen | Run `flux-cli doctor` on the computer. Live needs herdr 0.9.3 or newer for the server and for the herdr CLI of `fluxd`, and `herdr_control = true`. Update `fluxd` and Flux for Android. |
| Live says that the live terminal did not open | Read the error in the line above the output. Then read the herdr messages of the daemon, as the end of this page shows. |
| Live says `The live terminal stopped. Tap Live to try again.` | Live tried again 4 times, and each try failed. Or Android stopped the page of the terminal. Select **Live** to try again. If Live stops again, read the herdr messages of the daemon. |
| Live says that the computer stopped the live terminal | `fluxd` stopped the stream. A change of `herdr_control`, `herdr_terminals`, or the access of the device does this. A herdr server that stops also does this. Check the settings, then select **Live** again. |
| Live says to set a screen lock | Set a PIN, a pattern, or a password on the phone. |
| The pane on the computer keeps the size of the phone after Live | At the release, the desktop had no attached herdr client. The next herdr client that attaches sets the size. When the log of `fluxd` says that the terminal session ended with SIGKILL, the herdr CLI did not exit after the release. Attach a herdr client on the desktop again to set the size. |
| A reply says that the agent is not ready for input | herdr accepts input only for an agent that it detected. Run `herdr agent get PANE` on the computer. |
| A reply says that the agent waits for a choice | The agent shows a dialog. Pick a choice with the choice buttons or the key bar, then send the text again. |
| The log says that the herdr socket belongs to another user | Another user listens on the herdr socket path. Set `HERDR_SOCKET_PATH` to a socket in a folder that only you can write to. |
| The mic key is missing | The phone has no speech recognizer. Install Speech Recognition and Synthesis from Google, or another voice input app. |
| **Agents Window** is missing in **Control** on the Mac | Update `fluxd` and Flux for macOS. The tool shows in **Control** only when a computer in the scope accepts `flux.herdr`. |
| Dictation on the Mac says to allow Speech Recognition or the microphone | Select **Open Privacy Settings**, allow Flux, then start the dictation again. |
| Dictation on the Mac sends the audio to Apple | The Mac has no speech model for the language. Add the language under **Dictation** in **System Settings > Keyboard**, or choose a language under **On this Mac**. |
| Dictation says that Android downloads the speech model | Wait until the download is done, then start the dictation again. |
| Dictation says that the recognizer supports none of the phone languages | Select **Choose a language** under the field, then download a language in the picker. |
| Dictation uses the wrong language | Select the language button in the panel header, then select the language that you want. |
| Dictation says to stop Flux Microphone | Stop the microphone on the **Microphone** screen or in **Webcam** mode, then start the dictation again. |

To read the herdr messages of the daemon, run:

```sh
journalctl --user -u fluxd --no-pager | grep herdr
```
