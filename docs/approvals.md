# Fingerprint approval

[Documentation index](README.md)

Flux for Android, Flux for iOS, Flux for macOS, and Flux for Windows can approve `sudo` requests.
The Android phone asks for a fingerprint. The iPhone asks for Face ID or Touch ID, and the Mac asks for Touch ID.
Windows asks for Windows Hello: a fingerprint, a face, or the Windows Hello PIN.
The same device can approve the `hyprlock` lock screen, but not the Omarchy lock screen. See [lock screens](#lock-screens).
It can approve polkit requests only on a system with a setuid `polkit-agent-helper-1`. See [polkit](#polkit).
The device signs the request with its hardware-backed key.
The root helper verifies the signature against a root-owned public key.
If approval fails or times out, PAM continues to the password prompt.

The iPhone gets requests only while Flux is open on it.
The Mac and the iPhone need a Secure Enclave.
An iPhone without one, such as the iOS simulator, refuses each request.
A Mac without one has no Touch ID, so **Approve** fails with an error.
A Windows computer without Windows Hello refuses each request.
On Windows, the Windows Hello PIN can approve. Anyone who knows the PIN can approve at that computer. See the [security design](approve.md#windows).

## Open the fingerprint check at once

On Android, the switch **Open the fingerprint check at once** is on by default.
Find it in Settings, in the Security group.
When it is on, the fingerprint prompt opens over the approval screen as soon as a `sudo` request arrives.
The approval screen stays the same.
Touch the sensor to approve.
Tap **Cancel** to keep the screen with **Approve** and **Deny**.
The prompt does not open again for that request.
A touch on the sensor approves at once. Turn this switch off if you touch the sensor by habit.
If the phone has no strong fingerprint, or the sensor is locked, the request fails and the computer asks for the password.

The switch needs Android 12 or later. On Android 10 and 11, it stays off.
An enrollment never opens the prompt at once.

Read the [security design](approve.md) before you change the implementation.

## Enable sudo approval

The complete desktop install provides `/usr/lib/flux/flux-approve`.
The device needs a configured fingerprint, Face ID, Touch ID, or Windows Hello, and an active Flux connection.
Installation alone does not enable approval.

1. Open Flux on the phone, the iPhone, the Mac, or the Windows computer.
2. Check that the desktop is connected.
3. Start setup from your desktop account:

   ```sh
   sudo flux-cli approve setup
   ```

4. Select Enroll on the phone, the iPhone, the Mac, or the Windows computer.
5. Touch the fingerprint sensor, or confirm with Face ID, Touch ID, or Windows Hello.
6. Type the key code that the device shows, all 16 characters. Spaces, hyphens, and case do not matter. You have 3 tries.
7. Test in a new terminal:

   ```sh
   sudo -k
   sudo true
   ```

`flux-cli` compares the typed code with the code of the key that `fluxd` sent.
If the codes differ, it writes no key.
The device already uses its new key, so each approval fails until you run `sudo flux-cli approve enroll` again.
If the phone tells you to type `y`, type the code instead. The terminal needs all 16 characters.
The terminal does not show the code, because a program that runs as your user can write to your terminal.
It cannot change the screen of the phone.
Such a program can type into your terminal, for example with `wtype`, so run the enrollment only in a session that you trust.
See [the approval design](approve.md#enrollment-flow).

The terminal shows `Approve on <phone> for terminal <tty>`, and the phone shows the request.
Approve only a request that follows the command you just entered.
The phone shows the service, user, host, terminal, and time.
Check that the terminal on the phone is the terminal in the prompt.

When `sudo` stops before you approve, the helper ends the request on the phone.
The next `sudo` can then ask the phone at once.

The helper approves only for the user that asks.
It refuses a request that another user makes for your account, for example with the `targetpw` or `runaspw` option of sudoers.
PAM then asks for the password.

## PAM services

Setup checks the helper ownership and backs up the PAM file in `/etc/flux/approve/pam-backup/`.
It adds this line before the first authentication rule:

```text
auth sufficient pam_exec.so quiet stdout /usr/lib/flux/flux-approve
```

Flux does not enable `sshd` or `login`, and the helper refuses `sshd`.

### Lock screens

The Omarchy lock screen runs in `omarchy-shell`.
It uses its own PAM services, `omarchy-lock-password` and `omarchy-lock-fingerprint`.
Flux does not change them, so the phone cannot unlock the Omarchy lock screen.

The `hyprlock` service applies only when `hyprlock` is your lock screen.
To let the phone approve `hyprlock`, run:

```sh
sudo flux-cli approve enable hyprlock
```

When `hyprlock` is not installed, the command stops with an error.
When `hyprlock` is installed but another program locks the screen, the command changes nothing that you see.

### polkit

polkit does not tell PAM which user asks.
The helper can see it only when `polkit-agent-helper-1` runs with setuid root, as in polkit 125 and earlier, or on a distribution that still installs it that way.
polkit 126 and later on Arch Linux run the agent helper as the `polkit-agent-helper@.service` system service.
That service cannot reach the socket of `fluxd`, so a polkit request never reaches the phone.
On such a system, `sudo flux-cli approve enable polkit-1` refuses to add the helper, and `flux-cli approve` says why.
Do not weaken the sandbox of the polkit service to make approvals work.

On a system with a setuid `polkit-agent-helper-1`, run:

```sh
sudo flux-cli approve enable polkit-1
```

The helper then approves only a polkit request of the same user that the agent runs as.
Setup copies the vendor polkit file to `/etc/pam.d/polkit-1` when necessary.

For Omarchy systems with the sandboxed `polkit-agent-helper@.service`, the unofficial [flux-ios-approve](https://github.com/muness/flux-ios-approve) add-on bridges polkit to a root socket-activated broker without weakening the polkit sandbox, adds `ntfy.sh` wake alerts to plain `sudo`, and runs iPhone, fingerprint, and password approval in parallel.

## Optional iPhone wake before sudo

`sudo-phone` is a separate Linux command for an iPhone already enrolled for Flux sudo approval. It sends an ntfy reminder if that phone is offline, then waits up to 30 seconds before starting ordinary `sudo`. If the phone is already connected, it sends nothing. An alert error or a timeout falls back to ordinary `sudo`. Use plain `sudo` to skip the wait.

From the Flux checkout, build the wrapper and create a randomly named topic on `ntfy.sh`:

```sh
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/sudo-phone" ./scripts/sudo-phone

topic="flux-sudo-$(openssl rand -hex 16)"
cfg="${XDG_CONFIG_HOME:-$HOME/.config}/flux/sudo-phone.json"
(
    umask 077
    set -C
    mkdir -p "${cfg%/*}" &&
        printf '{"topic_url":"https://ntfy.sh/%s"}\n' "$topic" > "$cfg" &&
        printf 'Subscribe to this topic in ntfy: %s\n' "$topic"
)
```

The setup refuses to overwrite an existing config. Keep the topic name to yourself: anyone who knows it can read and post alerts. To use an authenticated topic instead, set `topic_url` to its full HTTPS URL and add an [ntfy access token](https://docs.ntfy.sh/publish/#access-tokens) in `token`. For a self-hosted server, enable [instant iOS notifications](https://docs.ntfy.sh/config/#ios-instant-notifications).

In ntfy on the iPhone, subscribe to the topic. In Shortcuts, make **Open Flux** with one **Open App → Flux** action. Lock the phone, wait for Flux to disconnect, then run `sudo -k` followed by `~/.local/bin/sudo-phone true`. Tap the ntfy alert, unlock the iPhone if asked, and approve in Flux.

The wrapper takes a command and its arguments, not `sudo` options. It does not change PAM or send command text. The notification opens Flux; it cannot approve or revive an expired request. To avoid sending the clipboard when the shortcut opens Flux, turn off **Send the clipboard when Flux opens** in Flux.

## Status, timeout, and removal

```sh
flux-cli approve
sudo flux-cli approve disable
sudo flux-cli approve remove
```

Disable removes the Flux PAM lines for all users.
When setup copied the vendor polkit file, disable removes `/etc/pam.d/polkit-1` again, so PAM uses the vendor file and its later updates.
A copy that an administrator changed stays, without the Flux line.

Remove deletes the enrolled phone public key of your user.
When no other user has a key, it also removes the Flux PAM lines.
When other users have keys, the PAM lines stay, and the command names those users.
`sudo flux-cli approve enroll` enrolls a phone without enabling a PAM service.

`sudo pacman -R omarchy-flux` and `sudo make uninstall` run `flux-cli approve disable` before they remove the helper.
The key files in `/etc/flux/approve` stay.

`flux-cli approve` also checks that `fluxd` answers on `/run/user/<uid>/flux/fluxd.sock`.
The helper uses only this socket. It does not read `FLUX_SOCKET` or `XDG_RUNTIME_DIR`.
The helper finds the user in `/etc/passwd`, so setup refuses a user of systemd-homed, SSSD, or LDAP.

The helper of `hyprlock` runs as your user, so it must reach the key file.
Setup sets the mode of `/etc/flux/approve` to 0755.
It also sets the mode of `/etc/flux` to 0755 when an earlier setup under a strict umask made it private.
If `flux-cli approve` cannot read the key file, run `sudo flux-cli approve setup` again, or run:

```sh
sudo chmod 755 /etc/flux /etc/flux/approve
```

`approve_timeout` in `config.toml` accepts 5 to 120 seconds.
The default is 20 seconds.
If the phone is disconnected, the helper stops immediately and PAM asks for the password.
Before the password prompt, the helper prints 1 line with the reason.
For example, `The request was denied on the phone.` or `The phone did not answer in time.`
The helper prints nothing when no key file exists, for the service `sshd`, when another user asks, and when the PAM caller stops.
The failure table in [the approval design](approve.md) lists the line for each case.

`flux-cli doctor` shows the `polkit-1` line of `flux-cli approve status` when `polkit-1` cannot ask the phone.
This happens when `polkit-agent-helper-1` does not run with setuid root.

| Path | Purpose |
| --- | --- |
| `/etc/flux/approve/<user>.pub` | Root-owned phone public key |
| `/usr/lib/flux/flux-approve` | PAM helper |
| `/etc/flux/approve/pam-backup/` | Original PAM configuration |
