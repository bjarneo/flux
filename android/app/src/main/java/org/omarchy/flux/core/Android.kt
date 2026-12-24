package org.omarchy.flux.core

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.UiModeManager
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.BatteryManager
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.provider.Settings
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import org.omarchy.flux.R
import org.omarchy.flux.protocol.groupKey
import org.omarchy.flux.ui.AgentAnswerActivity
import org.omarchy.flux.ui.MainActivity
import java.io.OutputStream
import java.util.concurrent.atomic.AtomicInteger

/** Small wrappers around Android APIs that the core uses. */
object Android {
    const val CHANNEL_SERVICE = "flux.service"
    const val CHANNEL_EVENTS = "flux.events"
    const val CHANNEL_RING = "flux.ring"
    const val CHANNEL_COMPUTER = "flux.computer"
    private const val TAG_COMPUTER = "computer"

    /** The most notifications that 1 computer shows at a time. A new one removes the oldest. */
    const val MAX_COMPUTER_NOTIFICATIONS = 10
    const val CHANNEL_APPROVE = "flux.approve"
    const val CHANNEL_AGENT_INPUT = "flux.agents.input"
    const val CHANNEL_AGENT_DONE = "flux.agents.done"
    const val CHANNEL_STREAM = "flux.stream"
    const val CHANNEL_LIVE = "flux.live"
    private const val TAG_AGENT = "agent"
    const val ID_SERVICE = 1
    const val ID_PAIR = 2
    const val ID_RING = 3
    const val ID_APPROVE = 4
    const val ID_STREAMS = 5
    const val ID_SSH = 6

    /** The request code of the PendingIntent that opens Chats. */
    private const val ID_OPEN_CHATS = 20

    /**
     * The ID of the next event notification. Threads share it, and it starts
     * from the clock, so that a new process does not replace the
     * notifications of the last one.
     */
    private val nextId = AtomicInteger(1000 + ((System.currentTimeMillis() / 1000) % 1_000_000_000L).toInt())

    fun deviceName(context: Context): String =
        Settings.Global.getString(context.contentResolver, Settings.Global.DEVICE_NAME)?.takeIf { it.isNotBlank() }
            ?: Build.MODEL

    fun onWifi(context: Context): Boolean {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return false
        return cm.allNetworks.any { n ->
            cm.getNetworkCapabilities(n)?.let {
                it.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || it.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
            } == true
        }
    }

    fun hasNotificationAccess(context: Context): Boolean =
        NotificationManagerCompat.getEnabledListenerPackages(context).contains(context.packageName)

    /** Returns the charge in percent and the charging state of the phone. */
    fun battery(context: Context): Pair<Int, Boolean> {
        val intent = context.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
        val level = intent?.getIntExtra(BatteryManager.EXTRA_LEVEL, -1) ?: -1
        val scale = intent?.getIntExtra(BatteryManager.EXTRA_SCALE, 100) ?: 100
        val plugged = (intent?.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0) ?: 0) != 0
        val pct = if (level >= 0 && scale > 0) level * 100 / scale else 0
        return pct to plugged
    }

    /**
     * Reads the clipboard as text. It returns null for an image. Android
     * returns null when the app has no focus. With [automatic], it reads
     * only plain text, and it returns null for a clip that the app marks as
     * sensitive, for example a password. A content address can stream
     * without end, so the clipboard sync does not read it on the main thread.
     */
    fun clipboardText(context: Context, automatic: Boolean = false): String? {
        val cm = context.getSystemService(ClipboardManager::class.java) ?: return null
        val clip = cm.primaryClip ?: return null
        if (clip.itemCount == 0) return null
        val item = clip.getItemAt(0)
        if (automatic) {
            if (sensitive(clip.description)) return null
            return item.text?.toString()
        }
        // For an image, coerceToText returns the content:// address.
        if (item.text == null && item.uri != null && clip.description.hasMimeType("image/*")) return null
        return item.coerceToText(context)?.toString()
    }

    /** True when the app that made the clip marks it as sensitive. Android 13 names the flag, but earlier apps set it too. */
    private fun sensitive(desc: ClipDescription?): Boolean =
        desc?.extras?.getBoolean("android.content.extra.IS_SENSITIVE", false) == true

    /**
     * True when the app that made the current clip marks it as sensitive.
     * A manual send uses it to tell a sensitive clip from an empty clipboard.
     */
    fun clipboardSensitive(context: Context): Boolean {
        val cm = context.getSystemService(ClipboardManager::class.java) ?: return false
        return runCatching { sensitive(cm.primaryClipDescription) }.getOrDefault(false)
    }

    /**
     * The time that ClipboardService set on the current clip, in
     * milliseconds, or 0 when the clipboard is empty. The system sets a new
     * time on each clip. The clipboard sync drops a clip whose time matches
     * the last clip that Flux sent, so 1 copy goes out once.
     */
    fun clipTimestamp(context: Context): Long {
        val cm = context.getSystemService(ClipboardManager::class.java) ?: return 0L
        return runCatching { cm.primaryClipDescription?.timestamp ?: 0L }.getOrDefault(0L)
    }

    /**
     * Puts text on the clipboard. It returns false when Android refuses the
     * clip, for example a clip that is too large for the system.
     */
    fun setClipboard(context: Context, text: String): Boolean {
        val cm = context.getSystemService(ClipboardManager::class.java) ?: return false
        return runCatching { cm.setPrimaryClip(ClipData.newPlainText("Flux", text)) }
            .onFailure { android.util.Log.w("FluxClipboard", "setting the clipboard failed", it) }
            .isSuccess
    }

    /**
     * Reads an image from the clipboard. It returns the address and the MIME
     * type of the image, or null when the clipboard holds no image that
     * Flux syncs. Android returns null when the app has no focus.
     */
    fun clipboardImage(context: Context, automatic: Boolean = false): Pair<Uri, String>? {
        val cm = context.getSystemService(ClipboardManager::class.java) ?: return null
        val clip = cm.primaryClip ?: return null
        if (clip.itemCount == 0) return null
        val item = clip.getItemAt(0)
        val uri = item.uri ?: return null
        if (item.text != null) return null
        val desc = clip.description
        if (automatic && sensitive(desc)) return null
        val types = (0 until desc.mimeTypeCount).map { desc.getMimeType(it) } +
            runCatching { context.contentResolver.getType(uri) }.getOrNull()
        val mime = ClipImage.pickType(types) ?: return null
        return uri to mime
    }

    /** Puts the image at [uri] on the clipboard. Flux must own the address. */
    fun setClipboardImage(context: Context, uri: Uri) {
        val cm = context.getSystemService(ClipboardManager::class.java) ?: return
        runCatching { cm.setPrimaryClip(ClipData.newUri(context.contentResolver, "Flux", uri)) }
            .onFailure { android.util.Log.w("FluxClipboard", "setting the clipboard image failed", it) }
    }

    /**
     * Android 12 and later: sets the night mode of the app, so that the
     * system splash screen and the -night resources match the theme.
     * [ThemeMode.System] removes the override. [ComputerThemes.applyNightMode]
     * gives the night mode of [ThemeMode.Computer].
     */
    fun setNightMode(context: Context, mode: ThemeMode) {
        if (Build.VERSION.SDK_INT < 31) return
        val night = when (mode) {
            ThemeMode.System, ThemeMode.Computer -> UiModeManager.MODE_NIGHT_AUTO
            ThemeMode.Light -> UiModeManager.MODE_NIGHT_NO
            ThemeMode.Dark -> UiModeManager.MODE_NIGHT_YES
        }
        context.getSystemService(UiModeManager::class.java)?.setApplicationNightMode(night)
    }

    fun createChannels(context: Context) {
        val nm = context.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL_SERVICE, "Connection", NotificationManager.IMPORTANCE_MIN).apply {
            description = "Keeps the link to your computers open"
            setShowBadge(false)
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL_EVENTS, "Events", NotificationManager.IMPORTANCE_DEFAULT).apply {
            description = "Received files, links, and pairing requests"
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL_COMPUTER, "From computers", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "Notifications that a computer sends, for example with flux-cli notify"
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL_RING, "Find my phone", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "Rings the phone when a computer asks"
            setSound(null, null)
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL_APPROVE, "Approvals", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "Asks you to approve sudo on a computer with your fingerprint"
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL_AGENT_INPUT, "Agents that need input", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "A coding agent in herdr on a computer waits for an approval or an answer"
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL_AGENT_DONE, "Agents that finish", NotificationManager.IMPORTANCE_DEFAULT).apply {
            description = "A coding agent in herdr on a computer finished its work"
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL_STREAM, "Stream requests", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "A computer asks to start the webcam or the mic of this phone"
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL_LIVE, "Live streams", NotificationManager.IMPORTANCE_LOW).apply {
            description = "Shows while the webcam or the mic of this phone streams to a computer"
            setShowBadge(false)
        })
    }

    /** Opens Flux on its current screen. */
    fun openApp(context: Context): PendingIntent = PendingIntent.getActivity(
        context, 0, Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )

    private fun canNotify(context: Context) = NotificationManagerCompat.from(context).areNotificationsEnabled()

    @Suppress("MissingPermission")
    fun showPairNotification(context: Context, name: String, key: String) {
        if (!canNotify(context)) return
        val n = NotificationCompat.Builder(context, CHANNEL_EVENTS)
            .setSmallIcon(R.drawable.ic_stat_flux)
            .setContentTitle("Pair with $name?")
            .setContentText("Open Flux and compare the key ${groupKey(key)}")
            .setContentIntent(openApp(context))
            .setAutoCancel(true)
            .setTimeoutAfter(INCOMING_TIMEOUT_SECONDS * 1000)
            .build()
        NotificationManagerCompat.from(context).notify(ID_PAIR, n)
    }

    @Suppress("MissingPermission")
    fun showEvent(context: Context, title: String, text: String, intent: Intent? = null) {
        if (!canNotify(context)) return
        val id = nextId.getAndIncrement()
        val pi = intent?.let {
            PendingIntent.getActivity(context, id, it.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE)
        } ?: openApp(context)
        val n = NotificationCompat.Builder(context, CHANNEL_EVENTS)
            .setSmallIcon(R.drawable.ic_stat_flux)
            .setContentTitle(title)
            .setContentText(text)
            .setContentIntent(pi)
            .setAutoCancel(true)
            .build()
        NotificationManagerCompat.from(context).notify(id, n)
    }

    /** The tag of the notifications from 1 computer. */
    private fun computerTag(deviceId: String) = "$TAG_COMPUTER:$deviceId"

    /**
     * Shows a notification from the computer [deviceId]. The notification
     * listener skips the notifications of Flux, so it does not go back to
     * the computer. The user can always remove it, whatever the computer
     * asks. Each computer shows at most [MAX_COMPUTER_NOTIFICATIONS], so
     * that a computer cannot use up the notifications of the app.
     */
    @Suppress("MissingPermission")
    fun showFromComputer(context: Context, deviceId: String, n: ComputerNotification) {
        if (!canNotify(context)) return
        val tag = computerTag(deviceId)
        val b = NotificationCompat.Builder(context, CHANNEL_COMPUTER)
            .setSmallIcon(R.drawable.ic_stat_flux)
            .setContentTitle(n.title)
            .setSubText(n.subText)
            .setWhen(n.time)
            .setShowWhen(true)
            .setContentIntent(openApp(context))
            .setAutoCancel(true)
        if (n.text.isNotEmpty()) {
            b.setContentText(n.text).setStyle(NotificationCompat.BigTextStyle().bigText(n.text))
        }
        runCatching {
            val nm = context.getSystemService(NotificationManager::class.java)
            val shown = nm.activeNotifications.filter { it.tag == tag && it.id != n.notificationId }.sortedBy { it.postTime }
            shown.take(maxOf(0, shown.size - (MAX_COMPUTER_NOTIFICATIONS - 1))).forEach { nm.cancel(tag, it.id) }
        }
        NotificationManagerCompat.from(context).notify(tag, n.notificationId, b.build())
    }

    /** Removes the notification [id] from the computer [deviceId], when the computer cancels it. */
    fun cancelFromComputer(context: Context, deviceId: String, id: String) {
        // The same key as ComputerNotification.notificationId.
        NotificationManagerCompat.from(context).cancel(computerTag(deviceId), "$deviceId:$id".hashCode())
    }

    /** Removes all notifications from the computer [deviceId], for example after an unpair. */
    fun cancelFromComputer(context: Context, deviceId: String) {
        val tag = computerTag(deviceId)
        runCatching {
            val nm = context.getSystemService(NotificationManager::class.java)
            nm.activeNotifications.filter { it.tag == tag }.forEach { nm.cancel(tag, it.id) }
        }
    }

    private fun agentId(deviceId: String, pane: String) = "$deviceId|$pane".hashCode()

    /**
     * Opens the chat of the agent in [pane] on the computer [deviceId]. The
     * agent notification and the agents widget use it. Back goes to Chats.
     */
    fun openAgent(context: Context, deviceId: String, pane: String, code: Int = agentId(deviceId, pane), id: String = "$deviceId|$pane"): PendingIntent {
        // The action and the identifier make this PendingIntent differ from
        // each other PendingIntent of Flux, also when the hash of the pane
        // is the same as another request code.
        val open = Intent(context, MainActivity::class.java)
            .setAction(MainActivity.ACTION_OPEN_AGENT)
            .setIdentifier(id)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
            .putExtra(MainActivity.EXTRA_DEVICE, deviceId)
            .putExtra(MainActivity.EXTRA_PANE, pane)
        return PendingIntent.getActivity(context, code, open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** Opens Chats, the first destination of the app. The header of the agents widget uses it. */
    fun openChats(context: Context): PendingIntent = PendingIntent.getActivity(
        context, ID_OPEN_CHATS,
        Intent(context, MainActivity::class.java).setAction(MainActivity.ACTION_OPEN_CHATS)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )

    /**
     * Shows that a herdr agent needs input or finished. Each pane has 1
     * notification, and a tap opens the screen of the agent. The actions
     * of [notice] answer the agent, see [agentNotice]. A second call for
     * the same pane updates the notification with no new sound. With
     * [onlyIfShown], it posts nothing when the user already removed the
     * notification.
     */
    @Suppress("MissingPermission")
    fun showAgent(
        context: Context,
        deviceId: String,
        computer: String,
        agent: HerdrAgent,
        notice: AgentNotice = agentNotice(agent, null, false, Build.VERSION.SDK_INT),
        onlyIfShown: Boolean = false,
    ) {
        if (!canNotify(context)) return
        val id = agentId(deviceId, agent.pane)
        if (onlyIfShown && !agentShown(context, id)) return
        val blocked = agent.status == AgentStatus.Blocked
        val b = NotificationCompat.Builder(context, if (blocked) CHANNEL_AGENT_INPUT else CHANNEL_AGENT_DONE)
            .setSmallIcon(R.drawable.ic_stat_flux)
            .setContentTitle(notice.title)
            .setSubText(computer)
            .setContentIntent(openAgent(context, deviceId, agent.pane))
            .setAutoCancel(true)
            .setOnlyAlertOnce(true)
            .setCategory(if (blocked) NotificationCompat.CATEGORY_REMINDER else NotificationCompat.CATEGORY_STATUS)
        if (notice.text.isNotEmpty()) b.setContentText(notice.text)
        if (notice.bigText.isNotEmpty()) b.setStyle(NotificationCompat.BigTextStyle().bigText(notice.bigText))
        for ((i, a) in notice.actions.withIndex()) b.addAction(agentAction(context, deviceId, agent.pane, a, i, notice.dialogId))
        NotificationManagerCompat.from(context).notify(TAG_AGENT, id, b.build())
    }

    /** True while the notification of the agent with [id] shows. */
    private fun agentShown(context: Context, id: Int): Boolean = runCatching {
        context.getSystemService(NotificationManager::class.java).activeNotifications.any { it.tag == TAG_AGENT && it.id == id }
    }.getOrDefault(true)

    /**
     * An action of the agent notification. From [ANSWER_SDK], a choice and
     * Reply start [AgentAnswerActivity], and Android asks for the unlock
     * before it. Before that, each action opens the thread. [dialogId] is the
     * dialog of the notice texts. The activity sends only for this dialog.
     */
    private fun agentAction(context: Context, deviceId: String, pane: String, a: NoticeAction, index: Int, dialogId: String): NotificationCompat.Action {
        val code = agentId(deviceId, pane) * 31 + index + 1
        val pi: PendingIntent
        val builder: NotificationCompat.Action.Builder
        if (a.kind == NoticeKind.Open) {
            pi = openAgent(context, deviceId, pane, code = code, id = "$deviceId|$pane|${a.label}")
            builder = NotificationCompat.Action.Builder(0, a.label, pi)
        } else {
            val intent = Intent(context, AgentAnswerActivity::class.java)
                .setIdentifier("$deviceId|$pane|${a.kind}|${a.key}")
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_NO_HISTORY)
                .putExtra(AgentAnswerActivity.EXTRA_DEVICE, deviceId)
                .putExtra(AgentAnswerActivity.EXTRA_PANE, pane)
                .putExtra(AgentAnswerActivity.EXTRA_CHOICE, a.key)
                .putExtra(AgentAnswerActivity.EXTRA_DIALOG, dialogId)
            // Reply needs a mutable intent, because RemoteInput writes the text into it.
            val flags = PendingIntent.FLAG_UPDATE_CURRENT or if (a.kind == NoticeKind.Reply) PendingIntent.FLAG_MUTABLE else PendingIntent.FLAG_IMMUTABLE
            pi = PendingIntent.getActivity(context, code, intent, flags)
            builder = NotificationCompat.Action.Builder(0, a.label, pi)
            if (a.kind == NoticeKind.Reply) {
                builder.addRemoteInput(androidx.core.app.RemoteInput.Builder(AgentAnswerActivity.KEY_TEXT).setLabel("Reply").build())
            }
            builder.setAuthenticationRequired(true)
        }
        return builder.build()
    }

    fun cancelAgent(context: Context, deviceId: String, pane: String) {
        NotificationManagerCompat.from(context).cancel(TAG_AGENT, agentId(deviceId, pane))
    }

    /** True when the phone lets Flux read the call state. */
    fun hasPhoneState(context: Context): Boolean =
        androidx.core.content.ContextCompat.checkSelfPermission(context, android.Manifest.permission.READ_PHONE_STATE) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED

    /** True when the phone lets Flux read the contacts. */
    fun hasContacts(context: Context): Boolean =
        androidx.core.content.ContextCompat.checkSelfPermission(context, android.Manifest.permission.READ_CONTACTS) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED

    /** The name of the contact with the phone number, or null without the contacts permission. */
    fun contactName(context: Context, number: String): String? {
        if (number.isBlank() || !hasContacts(context)) return null
        val uri = Uri.withAppendedPath(android.provider.ContactsContract.PhoneLookup.CONTENT_FILTER_URI, Uri.encode(number))
        return runCatching {
            context.contentResolver.query(uri, arrayOf(android.provider.ContactsContract.PhoneLookup.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst()) c.getString(0) else null
            }
        }.getOrNull()
    }

    /** A file in the public Downloads folder that is still being written. */
    class Download(val uri: Uri, val stream: OutputStream)

    fun createDownload(context: Context, name: String, mime: String?): Download {
        val values = ContentValues().apply {
            put(MediaStore.Downloads.DISPLAY_NAME, name)
            put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS)
            put(MediaStore.Downloads.IS_PENDING, 1)
            if (mime != null) put(MediaStore.Downloads.MIME_TYPE, mime)
        }
        val uri = context.contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
            ?: error("cannot create $name in Downloads")
        val stream = context.contentResolver.openOutputStream(uri) ?: error("cannot open $name")
        return Download(uri, stream)
    }

    fun finishDownload(context: Context, d: Download, ok: Boolean) {
        runCatching { d.stream.close() }
        if (!ok) {
            context.contentResolver.delete(d.uri, null, null)
            return
        }
        context.contentResolver.update(d.uri, ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }, null, null)
    }

    fun mimeType(name: String): String? {
        val ext = name.substringAfterLast('.', "").lowercase()
        if (ext.isEmpty()) return null
        return android.webkit.MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext)
    }
}
