# Transfer and workflow controls

[Documentation index](README.md)

## Desktop outbox

Queue files for a paired device, including a device that is offline:

```sh
flux-cli --device "Pixel 8" send "$HOME/Downloads/report.txt"
flux-cli transfers
```

The desktop stores a private copy of each queued file.
Later source changes do not change that copy.
The outbox survives a daemon restart and holds at most 100 files or folder archives.
Flux retries failed transfers with a delay of up to 256 seconds.
The Files page shows pending bytes, the last error, **Retry now**, and **Cancel**.

Use the transfer ID from the list to control a transfer:

```sh
flux-cli transfers retry TRANSFER_ID
flux-cli transfers cancel TRANSFER_ID
```

Updated Android, iOS, and macOS clients acknowledge each chunk.
After a reconnect, the desktop starts at the receiver's saved byte offset.
The receiver checks the SHA-256 checksum before it reports completion.
Older clients use the standard transfer and retry from the start after a failure.

The outbox applies to files sent from the desktop.
The existing iOS share-sheet queue remains separate.
The send command confirms that Flux queued the files.
To check completion, run `flux-cli transfers`.

## Offline iPhone shares

With wake alerts enabled for this pairing, select the iPhone in **Chat** or name it explicitly:

```sh
flux-cli --device "iPhone" clip "Meet at 5"
flux-cli --device "iPhone" url https://omarchy.org
flux-cli --device "iPhone" notify "Build finished"
```

The desktop queues the explicit share, including a ping, and requests a generic alert. The alert contains no shared content. Tap it to open Flux; the desktop must still be running and reachable over the paired link. The CLI reports when it queued the item instead of sending it live.

On the updated iPhone, **Chats** and the sending computer's chat show each explicit clipboard item with **Copy** and **Dismiss**. Nothing writes to the pasteboard until you choose **Copy** on that item. Undecided items expire after 15 minutes. A link opens only when you choose it. Ordinary automatic clipboard changes never queue or request alerts.

The desktop keeps text, notifications and clipboard images in memory for at most 15 minutes. Together, offline items for one phone must fit in 32 entries and 4 MiB. A restart, unpair, or revoked enrollment drops pending items. Files use the separate durable outbox above: enqueue requests a wake, but cancelling still removes the transfer. Without wake alerts the file still waits for the next normal connection. iOS does not offer SMS or dialing.

## Folder transfers

Drop a folder on the Files page, or pass its path to the CLI:

```sh
flux-cli --device "Pixel 8" send "$HOME/Documents/project"
```

Flux creates `project.zip` with the folder structure and empty folders intact.
The receiver saves the archive as a file.
Extract it with the receiving device's file manager.
Flux rejects symbolic links and special files inside the folder.

## Saved clipboard snippets

Select **Save** beside a clipboard entry.
The saved text or image stays after a restart.
Select **Saved snippets** to show saved entries only.
The search field searches the full text, including text outside the preview.
Select **Unsave** to delete the saved copy.
Select **Delete** beside an entry to remove it from both history and saved snippets.
Select **Clear history** in the header to clear all unpinned entries, or **Clear snippets** when viewing saved snippets.
Select a **History limit** chip (`10`, `25`, `50`, `100`) to configure how many history entries `fluxd` keeps.

The CLI also manages clipboard history:

```sh
flux-cli clipboard clear
flux-cli clipboard clear --all
flux-cli clipboard delete CLIP_ID
flux-cli clipboard limit 100
```

The CLI lists entries with their IDs:

```sh
flux-cli snippets
flux-cli snippets search "report"
flux-cli snippets save CLIP_ID 24h
flux-cli snippets copy CLIP_ID
flux-cli snippets remove CLIP_ID
```

Replace `CLIP_ID` with an ID from the list.
The duration is optional.
A snippet without a duration has no expiry.
Flux removes expired snippets within one minute, or when the daemon starts.
A separate recent-history entry can still contain the same content.

Flux keeps up to 100 saved snippets.
A text snippet can contain up to 1 MiB.
An image snippet can contain up to 16 MiB.

## Per-device access

The page of the device, for example **Phone**, has an **Access** card.
Each switch controls access for the selected device.
The feature must also be on for this computer. Each entry has a line that starts with `On.` or `Off.` and says what the device can do.
A feature that this computer turned off shows `Off.` and the switch stays dim.
Agent control also needs agent output access.
Agent terminals also need agent control access.

```sh
flux-cli --device "Pixel 8" device-settings
flux-cli --device "Pixel 8" device-settings clipboard false
flux-cli --device "Pixel 8" device-settings clipboard inherit
```

The keys are `clipboard`, `notifications`, `shareHome`, `remoteInput`, `remoteDesktop`, `herdr`, `herdrControl`, and `herdrTerminals`.
`false` blocks the feature for that device.
`true` permits it when the global settings permit it.
`inherit` removes the restriction.

The configuration stores restrictions by device ID:

```toml
[devices."DEVICE_ID"]
clipboard = false
herdrControl = false
```

## Notification rules

Select **Mute app for 1 hour** to suppress later notifications from that app on the selected phone.
The page shows the expiry and keeps **Remove rule** available after expiry.
The rule does not dismiss notifications on the phone.

The CLI also supports permanent rules and quiet hours:

```sh
flux-cli --device "Pixel 8" notification-rules add Messages mute 1h
flux-cli notification-rules add Calendar silent
flux-cli notification-rules quiet 22:00 07:00
flux-cli notification-rules
flux-cli notification-rules remove RULE_ID
```

An app name must match the phone notification's app name.
Use `*` to match all apps.
Without `--device`, a rule applies to all devices.
The last matching rule wins.
Quiet hours use the desktop's local time and can cross midnight.

| Mode | Result |
| --- | --- |
| `normal` | Apply normal notification behavior. |
| `silent` | Keep the notification and request no sound from the desktop notification service. |
| `mute` | Ignore new notifications that match the rule. |

The global notification switch and per-device restrictions still apply.

## Local automation

An automation rule runs an existing desktop command after a device event.
A new configuration has no rules.

First add a command:

```sh
flux-cli commands add "Transfer notice" 'notify-send "Flux" "A file arrived: $FLUX_FILE"'
flux-cli commands
```

Use its command ID in a rule:

```sh
flux-cli automation add file.received COMMAND_ID
flux-cli --device "Pixel 8" automation add battery.low COMMAND_ID 20
flux-cli --device "Pixel 8" automation add device.disconnected COMMAND_ID 60
flux-cli automation add agent.blocked COMMAND_ID
flux-cli automation
flux-cli automation remove RULE_ID
```

| Event | Trigger |
| --- | --- |
| `device.connected` | A paired device connects. |
| `device.disconnected` | A paired device stays offline for the wait of the rule after its link drops. The default wait is 30 seconds. |
| `file.received` | A received file completes. |
| `battery.low` | Battery charge falls below the threshold while the device does not charge. |
| `call.ringing` | The phone rings. The rule runs once for each call. |
| `call.missed` | The phone reports a missed call. |
| `notification.received` | The phone posts a new notification that is not silent. An update of a notification does not count. A muted app does not count. |
| `agent.blocked` | A herdr agent on this computer waits for input. |
| `agent.done` | A herdr agent on this computer stops work, and stays done or idle for 2 seconds. |

The number after the command ID is the threshold in percent for `battery.low`, and the wait in seconds for `device.disconnected`.
The default battery threshold is 15 percent.
A battery rule runs once per low-charge period.
The agent events come from this computer, so their rules take no `--device`.
The first agent list after herdr starts runs no rule.

To lock the computer when the phone leaves, add a lock command, then a rule for `device.disconnected` with the ID that `flux-cli commands` shows:

```sh
flux-cli commands add "Lock screen" omarchy-system-lock
flux-cli commands
flux-cli --device "Pixel 8" automation add device.disconnected COMMAND_ID 60
```

A phone that leaves the Wi-Fi can connect again at once through Tailscale.
The link then stays up, and the rule does not run.

A rule has a default cooldown of 60 seconds per device.
An agent rule has the cooldown for each agent, and a notification rule for each app.
Set `cooldown` in its `[[automation_rules]]` table to change that interval.
Set `after` in that table to change the wait of a `device.disconnected` rule.
Set `disabled = true` in that table to disable the rule.
Each command has a one-minute time limit.
Rules run one at a time, in the order of their events.

The command receives these environment variables:

- `FLUX_EVENT` contains the event name.
- `FLUX_DEVICE_ID` contains the device ID. It is empty for an agent event.
- `FLUX_FILE` contains the received file path for a file event.
- `FLUX_BATTERY` contains the charge for a battery event.
- `FLUX_CALLER` contains the contact name, else the number, for a call event. `FLUX_CALLER_NUMBER` contains the number when the phone sends it.
- `FLUX_APP`, `FLUX_TITLE`, and `FLUX_TEXT` contain the app name, the title, and the text of a notification event.
- `FLUX_AGENT`, `FLUX_AGENT_TITLE`, `FLUX_AGENT_PROJECT`, `FLUX_AGENT_PANE`, and `FLUX_AGENT_STATUS` contain the kind, the task title, the project, the herdr pane, and the status of an agent event.

This example rings the phone when an agent waits for input:

```sh
flux-cli commands add "Ring for an agent" 'flux-cli ring'
flux-cli automation add agent.blocked COMMAND_ID
```

Quote these variables when a command uses them as arguments.
Flux passes event data through the environment, without inserting it into the command text.

## Agent diff review

On Android, open an agent and select **Changes** in the menu, **Review changes** on a changes card, or **Review changes** in the dock of a finished agent.
A sheet shows each changed file with its counts, tracked changes, and previews of new text files.
Close the sheet to return to the thread.

On iOS, open an agent and select **Changes** in the menu, **Review changes** on a changes card, or **Review changes** in the dock of a finished agent.
On macOS, select **Changes** in the header of the agent, or press Command-D.
The sheet shows the same files as on Android.
Close the sheet to return to the thread.
The view shows the working tree, including changes made by other tools or the user.
It does not attribute each change to the agent.

The daemon limits each preview to 512 KiB before color codes.
It previews new text files up to 128 KiB and labels binary files.
It does not follow untracked symbolic links or run Git external diff tools.

## Remote desktop audio

On Android or macOS, select **Audio on** in the remote desktop controls.
On iOS, open the speaker menu and select **Start desktop audio**.
The audio control restarts the screen stream with the selected audio state.
Use **Mute** or the volume control to change local playback.
Audio stops with the remote desktop session.

The computer needs `pw-record` from PipeWire.
Flux captures the default output monitor, without changing the computer's output volume.
Audio uses stereo, 48 kHz, signed 16-bit PCM through the existing authenticated stream.
Its uncompressed data rate is about 1.54 Mbit/s.
To hear the computer on the phone without the remote desktop, use the [phone as speaker](camera.md#phone-as-speaker).

## State files

These folders are inside the Flux data directory, normally `~/.local/share/flux`:

| Folder | Content |
| --- | --- |
| `outbox` | Private queued file copies and transfer records. |
| `incoming` | Partial resumable receives and completion receipts. |
| `snippets` | Saved clipboard text and images. |

When another resumable offer arrives, the receiver removes inactive partial files and receipts older than seven days.
The phone and Mac keep partial files in private app storage.
The desktop removes queued transfers when the destination becomes unpaired.
